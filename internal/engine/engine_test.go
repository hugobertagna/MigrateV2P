package engine

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"migratev2p/internal/model"
	"migratev2p/internal/store"
)

type fakeSrc struct {
	mu    sync.Mutex
	state map[string]string
	calls []string
}

func (f *fakeSrc) rec(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeSrc) PowerState(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state[id], nil
}
func (f *fakeSrc) GuestShutdown(_ context.Context, id string) error {
	f.rec("shutdown " + id)
	f.mu.Lock()
	f.state[id] = "POWERED_OFF"
	f.mu.Unlock()
	return nil
}
func (f *fakeSrc) PowerOff(_ context.Context, id string) error { f.rec("off " + id); return nil }
func (f *fakeSrc) PowerOn(_ context.Context, id string) error {
	f.rec("on " + id)
	f.mu.Lock()
	f.state[id] = "POWERED_ON"
	f.mu.Unlock()
	return nil
}

type fakeTgt struct {
	taken   map[int]bool
	started []int
}

func (f *fakeTgt) ExistingVMIDs(context.Context) (map[int]bool, error) { return f.taken, nil }
func (f *fakeTgt) NextID(context.Context) (int, error)                 { return 103, nil }
func (f *fakeTgt) StartVM(_ context.Context, _ string, id int) error {
	f.started = append(f.started, id)
	return nil
}

type fakeXfer struct{ err error }

func (f fakeXfer) Copy(_ context.Context, _ model.Wave, it model.WaveItem, p func(int, string)) ([]string, error) {
	p(50, "moitié")
	if f.err != nil {
		return nil, f.err
	}
	return []string{"local-lvm:vm-" + strconv.Itoa(it.VMID) + "-disk-0"}, nil
}

type fakePrep struct{ disks []string }

func (f *fakePrep) Prepare(_ context.Context, _ model.WaveItem, d []string, _ func(string)) error {
	f.disks = d
	return nil
}

func vm() model.SourceVM {
	return model.SourceVM{ID: "vm-10", Name: "srv-web-01", OSFamily: model.OSLinux, ToolsRunning: true,
		NICs: []model.NIC{{MAC: "00:50:56:a1:12:01", IPs: []model.IPAddr{{Address: "10.10.20.11", Prefix: 24}}}}}
}

func setup(t *testing.T, mode string, xerr error) (*Engine, *fakeSrc, *fakeTgt, *fakePrep) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Update(func(st *store.State) error {
		st.Waves = []model.Wave{{ID: "w1", Mode: mode, Items: []model.WaveItem{{VM: vm(), TargetNode: "pve3", VMID: 103, Status: model.StatusPending}}}}
		return nil
	})
	src := &fakeSrc{state: map[string]string{"vm-10": "POWERED_ON"}}
	tgt := &fakeTgt{taken: map[int]bool{100: true, 101: true, 102: true}}
	prep := &fakePrep{}
	e := &Engine{Store: s, Src: src, Tgt: tgt, Xfer: fakeXfer{xerr}, Prep: prep, Poll: time.Millisecond, ShutdownTimeout: time.Second}
	return e, src, tgt, prep
}

func item(e *Engine) model.WaveItem {
	var it model.WaveItem
	e.Store.View(func(st *store.State) { it = st.Waves[0].Items[0] })
	return it
}

func TestTestModeRestartsSourceAndDoesNotStartCopy(t *testing.T) {
	e, src, tgt, prep := setup(t, model.ModeTest, nil)
	e.RunWave(context.Background(), "w1")
	it := item(e)
	if it.Status != model.StatusDone {
		t.Fatalf("status %s err %s", it.Status, it.Error)
	}
	if src.state["vm-10"] != "POWERED_ON" {
		t.Fatal("source must be running again after a test")
	}
	if len(tgt.started) != 0 {
		t.Fatal("test copy must not be started automatically")
	}
	if !reflect.DeepEqual(prep.disks, []string{"local-lvm:vm-103-disk-0"}) {
		t.Fatalf("prepare got %v", prep.disks)
	}
}

func TestTestModeFailureStillRestartsSource(t *testing.T) {
	e, src, _, _ := setup(t, model.ModeTest, errors.New("import en échec"))
	e.RunWave(context.Background(), "w1")
	if item(e).Status != model.StatusFailed {
		t.Fatal("want failed")
	}
	if src.state["vm-10"] != "POWERED_ON" {
		t.Fatalf("source left off after failure: %v", src.calls)
	}
}

func TestCutoverLeavesSourceOffAndStartsCopy(t *testing.T) {
	e, src, tgt, _ := setup(t, model.ModeCutover, nil)
	e.RunWave(context.Background(), "w1")
	if src.state["vm-10"] != "POWERED_OFF" {
		t.Fatal("cutover must leave the source off")
	}
	if len(tgt.started) != 1 || tgt.started[0] != 103 {
		t.Fatalf("started %v", tgt.started)
	}
}

func TestVMIDTakenMeanwhileIsReallocated(t *testing.T) {
	e, _, tgt, _ := setup(t, model.ModeTest, nil)
	tgt.taken[103] = true
	e.RunWave(context.Background(), "w1")
	if got := item(e).VMID; got != 104 {
		t.Fatalf("vmid %d, want 104", got)
	}
}

func TestBlockedVMFailsBeforeTouchingSource(t *testing.T) {
	e, src, _, _ := setup(t, model.ModeTest, nil)
	_ = e.Store.Update(func(st *store.State) error {
		st.Waves[0].Items[0].VM.HasSnapshots = true
		return nil
	})
	e.RunWave(context.Background(), "w1")
	if item(e).Status != model.StatusFailed || len(src.calls) != 0 {
		t.Fatalf("must fail at check without source calls: %v", src.calls)
	}
}

func TestSourceInterfaceHasNoDestructiveMethod(t *testing.T) {
	ty := reflect.TypeOf((*Source)(nil)).Elem()
	for i := 0; i < ty.NumMethod(); i++ {
		n := strings.ToLower(ty.Method(i).Name)
		for _, bad := range []string{"delete", "destroy", "remove", "unregister", "snapshot", "reconfig"} {
			if strings.Contains(n, bad) {
				t.Fatalf("Source exposes destructive method %s", ty.Method(i).Name)
			}
		}
	}
}
