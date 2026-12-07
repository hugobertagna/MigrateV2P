// Package engine runs migration waves step by step.
package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"migratev2p/internal/guestnet"
	"migratev2p/internal/model"
	"migratev2p/internal/proxmox"
	"migratev2p/internal/store"
)

// Source is what the engine may do on VMware. It deliberately has no delete,
// reconfigure or snapshot operation.
type Source interface {
	PowerState(ctx context.Context, vmID string) (string, error)
	GuestShutdown(ctx context.Context, vmID string) error
	PowerOff(ctx context.Context, vmID string) error
	PowerOn(ctx context.Context, vmID string) error
}

// Target is what the engine needs from Proxmox besides the copy itself.
type Target interface {
	ExistingVMIDs(ctx context.Context) (map[int]bool, error)
	NextID(ctx context.Context) (int, error)
	StartVM(ctx context.Context, node string, vmid int) error
}

// Transfer copies one VM to Proxmox and returns the disk volume ids of the copy.
type Transfer interface {
	Copy(ctx context.Context, w model.Wave, item model.WaveItem, progress func(pct int, detail string)) ([]string, error)
}

// Preparer adapts the copied disks offline (drivers, network config).
type Preparer interface {
	Prepare(ctx context.Context, item model.WaveItem, disks []string, log func(string)) error
}

// Step names.
const (
	StepCheck    = "check"
	StepShutdown = "shutdown"
	StepCopy     = "copy"
	StepRestart  = "restart_source"
	StepPrepare  = "prepare"
	StepStart    = "start"
)

var labels = map[string]string{
	StepCheck:    "Vérifications",
	StepShutdown: "Extinction source",
	StepCopy:     "Copie des disques",
	StepRestart:  "Source rallumée",
	StepPrepare:  "Préparation hors ligne",
	StepStart:    "Démarrage sur Proxmox",
}

// StepsFor returns the step list of a mode.
func StepsFor(mode string) []model.Step {
	names := []string{StepCheck, StepShutdown, StepCopy, StepRestart, StepPrepare}
	if mode == model.ModeCutover {
		names = []string{StepCheck, StepShutdown, StepCopy, StepPrepare, StepStart}
	}
	out := make([]model.Step, len(names))
	for i, n := range names {
		out[i] = model.Step{Name: n, Label: labels[n], Status: model.StatusPending}
	}
	return out
}

// Engine orchestrates waves.
type Engine struct {
	Store           *store.Store
	Src             Source
	Tgt             Target
	Xfer            Transfer
	Prep            Preparer
	ShutdownTimeout time.Duration
	Poll            time.Duration

	mu      sync.Mutex
	running map[string]context.CancelFunc
}

// ErrRunning is returned when a wave is already running.
var ErrRunning = errors.New("vague déjà en cours")

// Start launches a wave in the background.
func (e *Engine) Start(waveID string) error {
	e.mu.Lock()
	if e.running == nil {
		e.running = map[string]context.CancelFunc{}
	}
	if _, ok := e.running[waveID]; ok {
		e.mu.Unlock()
		return ErrRunning
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.running[waveID] = cancel
	e.mu.Unlock()
	go func() {
		defer func() {
			e.mu.Lock()
			delete(e.running, waveID)
			e.mu.Unlock()
			cancel()
		}()
		e.RunWave(ctx, waveID)
	}()
	return nil
}

// Running reports how many waves are running.
func (e *Engine) Running() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.running)
}

// Cancel stops a running wave (the current step is interrupted; test-mode sources are powered back on).
func (e *Engine) Cancel(waveID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.running[waveID]; ok {
		c()
		return true
	}
	return false
}

// RunWave runs a wave synchronously.
func (e *Engine) RunWave(ctx context.Context, waveID string) {
	var n, par int
	now := time.Now()
	_ = e.Store.Update(func(st *store.State) error {
		w := findWave(st, waveID)
		if w == nil {
			return errors.New("vague introuvable")
		}
		w.Status, w.Started, w.Finished = model.StatusRunning, &now, nil
		n, par = len(w.Items), w.Parallelism
		return nil
	})
	if par < 1 {
		par = 1
	}
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		var status string
		e.Store.View(func(st *store.State) { status = findWave(st, waveID).Items[i].Status })
		if status == model.StatusDone {
			continue // resumable: done items are not redone
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			e.runItem(ctx, waveID, i)
		}(i)
	}
	wg.Wait()
	end := time.Now()
	_ = e.Store.Update(func(st *store.State) error {
		w := findWave(st, waveID)
		w.Finished = &end
		w.Status = model.StatusDone
		for _, it := range w.Items {
			if it.Status == model.StatusFailed {
				w.Status = model.StatusFailed
			}
		}
		return nil
	})
}

func findWave(st *store.State, id string) *model.Wave {
	for i := range st.Waves {
		if st.Waves[i].ID == id {
			return &st.Waves[i]
		}
	}
	return nil
}

type itemCtx struct {
	e      *Engine
	waveID string
	idx    int
}

func (c itemCtx) mutate(fn func(w *model.Wave, it *model.WaveItem)) {
	_ = c.e.Store.Update(func(st *store.State) error {
		w := findWave(st, c.waveID)
		fn(w, &w.Items[c.idx])
		return nil
	})
}

func (c itemCtx) log(level, format string, a ...any) {
	c.mutate(func(_ *model.Wave, it *model.WaveItem) {
		it.Logs = append(it.Logs, model.LogLine{At: time.Now(), Level: level, Msg: fmt.Sprintf(format, a...)})
		if len(it.Logs) > 500 {
			it.Logs = it.Logs[len(it.Logs)-500:]
		}
	})
}

func (c itemCtx) step(name, status string, progress int, detail string) {
	c.mutate(func(_ *model.Wave, it *model.WaveItem) {
		for i := range it.Steps {
			if it.Steps[i].Name == name {
				it.Steps[i].Status, it.Steps[i].Progress, it.Steps[i].Detail = status, progress, detail
			}
		}
	})
}

func (e *Engine) runItem(ctx context.Context, waveID string, idx int) {
	c := itemCtx{e, waveID, idx}
	var w model.Wave
	var it model.WaveItem
	e.Store.View(func(st *store.State) {
		w = findWave(st, waveID).Clone()
		it = w.Items[idx]
	})
	c.mutate(func(_ *model.Wave, it *model.WaveItem) {
		it.Status, it.Error, it.Steps = model.StatusRunning, "", StepsFor(w.Mode)
	})
	current := ""
	fail := func(err error) {
		c.step(current, model.StatusFailed, 0, err.Error())
		c.log("error", "%s : %v", labels[current], err)
		c.mutate(func(_ *model.Wave, it *model.WaveItem) { it.Status, it.Error = model.StatusFailed, err.Error() })
	}
	begin := func(name string) { current = name; c.step(name, model.StatusRunning, 0, "") }
	done := func(detail string) { c.step(current, model.StatusDone, 100, detail) }

	// --- Vérifications
	begin(StepCheck)
	if is := model.Check(it.VM); model.Blocked(is) {
		for _, i := range is {
			if i.Severity == model.SevBlock {
				fail(errors.New(i.Message))
				return
			}
		}
	}
	if err := guestnet.Validate(it.VM.NICs); err != nil {
		fail(err)
		return
	}
	done("")

	// --- Extinction
	begin(StepShutdown)
	state, err := e.Src.PowerState(ctx, it.VM.ID)
	if err != nil {
		fail(err)
		return
	}
	wasOn := state == "POWERED_ON"
	if wasOn && w.Mode == model.ModeTest {
		// Whatever happens next, a test must leave the source running as it was.
		defer func() {
			if s, err := e.Src.PowerState(context.Background(), it.VM.ID); err == nil && s != "POWERED_ON" {
				if err := e.Src.PowerOn(context.Background(), it.VM.ID); err != nil {
					c.log("error", "Impossible de rallumer la VM source : %v", err)
				} else {
					c.log("warn", "VM source rallumée après interruption")
				}
			}
		}()
	}
	if wasOn {
		if err := e.shutdown(ctx, c, it.VM, w.ForceOff); err != nil {
			fail(err)
			return
		}
		done("Arrêt propre")
	} else {
		done("Déjà éteinte")
	}

	// --- Copie
	begin(StepCopy)
	if vmid, err := e.ensureFreeVMID(ctx, it.VMID); err != nil {
		fail(err)
		return
	} else if vmid != it.VMID {
		c.log("warn", "VMID %d pris entre-temps, utilisation de %d", it.VMID, vmid)
		it.VMID = vmid
		c.mutate(func(_ *model.Wave, x *model.WaveItem) { x.VMID = vmid })
	}
	c.log("info", "Copie vers VM %d sur %s", it.VMID, it.TargetNode)
	disks, err := e.Xfer.Copy(ctx, w, it, func(pct int, detail string) { c.step(StepCopy, model.StatusRunning, pct, detail) })
	if err != nil {
		fail(err)
		return
	}
	done(fmt.Sprintf("%d disque(s)", len(disks)))

	// --- Rallumage (test)
	if w.Mode == model.ModeTest {
		begin(StepRestart)
		if wasOn {
			if err := e.Src.PowerOn(ctx, it.VM.ID); err != nil {
				fail(err)
				return
			}
			c.log("info", "VM source rallumée")
			done("")
		} else {
			c.step(StepRestart, model.StatusSkipped, 100, "Était éteinte")
		}
	}

	// --- Préparation
	begin(StepPrepare)
	if err := e.Prep.Prepare(ctx, it, disks, func(s string) { c.log("info", "%s", s) }); err != nil {
		fail(err)
		return
	}
	done("")

	// --- Démarrage (bascule)
	if w.Mode == model.ModeCutover {
		begin(StepStart)
		if err := e.Tgt.StartVM(ctx, it.TargetNode, it.VMID); err != nil {
			fail(err)
			return
		}
		done("")
	}
	c.mutate(func(_ *model.Wave, x *model.WaveItem) { x.Status = model.StatusDone })
	c.log("info", "Migration terminée")
}

func (e *Engine) shutdown(ctx context.Context, c itemCtx, vm model.SourceVM, forceOff bool) error {
	timeout, poll := e.ShutdownTimeout, e.Poll
	if timeout == 0 {
		timeout = 5 * time.Minute
	}
	if poll == 0 {
		poll = 3 * time.Second
	}
	if vm.ToolsRunning {
		c.log("info", "Arrêt invité demandé (VMware Tools)")
		if err := e.Src.GuestShutdown(ctx, vm.ID); err != nil {
			c.log("warn", "Arrêt invité refusé : %v", err)
		} else {
			deadline := time.Now().Add(timeout)
			for time.Now().Before(deadline) {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(poll):
				}
				if s, err := e.Src.PowerState(ctx, vm.ID); err == nil && s == "POWERED_OFF" {
					c.log("info", "VM éteinte")
					return nil
				}
			}
			c.log("warn", "Arrêt invité trop long")
		}
	}
	if !forceOff {
		return errors.New("arrêt propre impossible et extinction forcée non autorisée")
	}
	c.log("warn", "Extinction forcée (autorisée pour cette vague)")
	return e.Src.PowerOff(ctx, vm.ID)
}

func (e *Engine) ensureFreeVMID(ctx context.Context, want int) (int, error) {
	taken, err := e.Tgt.ExistingVMIDs(ctx)
	if err != nil {
		return 0, err
	}
	if want > 0 && !taken[want] {
		return want, nil
	}
	next, err := e.Tgt.NextID(ctx)
	if err != nil {
		return 0, err
	}
	return proxmox.AllocateVMIDs(next, 1, taken)[0], nil
}
