// Package api serves MigrateV2P's REST API and web UI.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"migratev2p/internal/config"
	"migratev2p/internal/engine"
	"migratev2p/internal/guestnet"
	"migratev2p/internal/model"
	"migratev2p/internal/store"
)

// Version is the product version shown in the UI.
const Version = "1.0.0"

// Server is the HTTP layer.
type Server struct {
	cfgPath string
	st      *store.Store
	// NewBackend rebuilds the backend after a settings change.
	NewBackend func(cfg *config.Config) Backend
	UI         fs.FS

	mu      sync.RWMutex
	cfg     *config.Config
	backend Backend
	inv     []HostInventory
	invAt   time.Time
	invLoad sync.Mutex // one vCenter read at a time; concurrent callers share it
}

// NewServer wires the server.
func NewServer(cfg *config.Config, cfgPath string, st *store.Store, ui fs.FS, newBackend func(*config.Config) Backend) *Server {
	return &Server{cfg: cfg, cfgPath: cfgPath, st: st, UI: ui, NewBackend: newBackend, backend: newBackend(cfg)}
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/inventory", s.inventory)
	mux.HandleFunc("GET /api/target", s.target)
	mux.HandleFunc("GET /api/mappings", s.getMappings)
	mux.HandleFunc("PUT /api/mappings", s.putMappings)
	mux.HandleFunc("PUT /api/vms/{id}/network", s.putManualNet)
	mux.HandleFunc("GET /api/waves", s.listWaves)
	mux.HandleFunc("POST /api/waves", s.createWave)
	mux.HandleFunc("GET /api/waves/{id}", s.getWave)
	mux.HandleFunc("POST /api/waves/{id}/start", s.startWave)
	mux.HandleFunc("POST /api/waves/{id}/cancel", s.cancelWave)
	mux.HandleFunc("POST /api/waves/{id}/items/{idx}/boot", s.bootCopy)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	mux.HandleFunc("POST /api/settings/check", s.checkSettings)
	mux.Handle("GET /", http.FileServerFS(s.UI))
	return s.secure(mux)
}

func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:; script-src 'self'")
		s.mu.RLock()
		ui := s.cfg.UI
		s.mu.RUnlock()
		if ui.PasswordHash != "" {
			u, p, ok := r.BasicAuth()
			if !ok || u != ui.User || !config.CheckPassword(ui.PasswordHash, p) {
				w.Header().Set("WWW-Authenticate", `Basic realm="MigrateV2P"`)
				http.Error(w, "authentification requise", http.StatusUnauthorized)
				return
			}
		}
		// CSRF: state-changing calls must be JSON (browsers can't send that cross-site without CORS).
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "Content-Type application/json requis", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(v)
}

func (s *Server) be() Backend {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.backend
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// ---- status

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	demo := s.cfg.Demo
	pve := s.cfg.Proxmox.URL
	s.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"version": Version, "demo": demo, "source": s.be().Name(), "proxmox": pve})
}

// ---- inventory

// VMView is a VM with its pre-migration findings.
type VMView struct {
	model.SourceVM
	Issues []model.Issue `json:"issues"`
}

// HostView is a host with annotated VMs.
type HostView struct {
	Name       string   `json:"name"`
	Datacenter string   `json:"datacenter,omitempty"`
	Cluster    string   `json:"cluster,omitempty"`
	VMs        []VMView `json:"vms"`
	Error      string   `json:"error,omitempty"`
}

func (s *Server) loadInventory(ctx context.Context, refresh bool) ([]HostInventory, error) {
	asked := time.Now()
	fresh := func() ([]HostInventory, bool) {
		s.mu.RLock()
		defer s.mu.RUnlock()
		if s.inv == nil {
			return nil, false
		}
		if refresh {
			return s.inv, s.invAt.After(asked) // a read finished after this refresh was asked
		}
		return s.inv, time.Since(s.invAt) < 10*time.Minute
	}
	if inv, ok := fresh(); ok {
		return inv, nil
	}
	s.invLoad.Lock()
	defer s.invLoad.Unlock()
	if inv, ok := fresh(); ok { // another request loaded it while we waited
		return inv, nil
	}
	// Detached from the browser request: a closed tab must not cancel a long read.
	lctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	inv, err := s.be().Inventory(lctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.inv, s.invAt = inv, time.Now()
	s.mu.Unlock()
	return inv, nil
}

// withManual overlays the NIC data the user typed in.
func withManual(vm model.SourceVM, manual map[string][]model.NIC) model.SourceVM {
	m, ok := manual[vm.ID]
	if !ok {
		return vm
	}
	nics := append([]model.NIC(nil), vm.NICs...)
	for i := range nics {
		for _, mn := range m {
			if strings.EqualFold(mn.MAC, nics[i].MAC) && len(mn.IPs) > 0 {
				nics[i].IPs, nics[i].Gateway, nics[i].DNS, nics[i].Manual = mn.IPs, mn.Gateway, mn.DNS, true
			}
		}
	}
	vm.NICs = nics
	return vm
}

func (s *Server) inventory(w http.ResponseWriter, r *http.Request) {
	inv, err := s.loadInventory(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	var manual map[string][]model.NIC
	s.st.View(func(st *store.State) { manual = st.ManualIP })
	out := make([]HostView, 0, len(inv))
	for _, h := range inv {
		hv := HostView{Name: h.Name, Datacenter: h.Datacenter, Cluster: h.Cluster, Error: h.Error, VMs: []VMView{}}
		for _, v := range h.VMs {
			v = withManual(v, manual)
			hv.VMs = append(hv.VMs, VMView{SourceVM: v, Issues: model.Check(v)})
		}
		out = append(out, hv)
	}
	s.mu.RLock()
	at := s.invAt
	s.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"source": s.be().Name(), "updated": at, "hosts": out})
}

func (s *Server) findVM(ctx context.Context, id string) (model.SourceVM, bool, error) {
	inv, err := s.loadInventory(ctx, false)
	if err != nil {
		return model.SourceVM{}, false, err
	}
	for _, h := range inv {
		for _, v := range h.VMs {
			if v.ID == id {
				return v, true, nil
			}
		}
	}
	return model.SourceVM{}, false, nil
}

func (s *Server) target(w http.ResponseWriter, r *http.Request) {
	t, err := s.be().Target(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, 200, t)
}

// ---- mappings

func (s *Server) getMappings(w http.ResponseWriter, r *http.Request) {
	var m model.Mappings
	s.st.View(func(st *store.State) { m = st.Mappings })
	writeJSON(w, 200, m)
}

func (s *Server) putMappings(w http.ResponseWriter, r *http.Request) {
	var m model.Mappings
	if err := readJSON(r, &m); err != nil {
		writeErr(w, 400, err)
		return
	}
	for pg, t := range m.Networks {
		if t.VLAN < 0 || t.VLAN > 4094 {
			writeErr(w, 400, fmt.Errorf("VLAN invalide pour %s", pg))
			return
		}
	}
	if err := s.st.Update(func(st *store.State) error { st.Mappings = m; return nil }); err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, m)
}

func (s *Server) putManualNet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var nics []model.NIC
	if err := readJSON(r, &nics); err != nil {
		writeErr(w, 400, err)
		return
	}
	if err := guestnet.Validate(nics); err != nil {
		writeErr(w, 400, err)
		return
	}
	if _, ok, err := s.findVM(r.Context(), id); err != nil || !ok {
		writeErr(w, 404, errors.New("VM inconnue"))
		return
	}
	for i := range nics {
		nics[i].Manual = true
	}
	_ = s.st.Update(func(st *store.State) error { st.ManualIP[id] = nics; return nil })
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- waves

// WaveSummary is a wave without per-item logs.
type WaveSummary struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Mode     string     `json:"mode"`
	Status   string     `json:"status"`
	Created  time.Time  `json:"created"`
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
	Total    int        `json:"total"`
	Done     int        `json:"done"`
	Failed   int        `json:"failed"`
	SizeGB   int        `json:"size_gb"`
	Progress int        `json:"progress"`
}

// Summarize computes a wave's counters and overall progress.
func Summarize(w model.Wave) WaveSummary {
	ws := WaveSummary{ID: w.ID, Name: w.Name, Mode: w.Mode, Status: w.Status, Created: w.Created, Started: w.Started, Finished: w.Finished, Total: len(w.Items)}
	sum := 0
	for _, it := range w.Items {
		ws.SizeGB += it.VM.TotalDiskGB()
		switch it.Status {
		case model.StatusDone:
			ws.Done++
		case model.StatusFailed:
			ws.Failed++
		}
		sum += ItemProgress(it)
	}
	if len(w.Items) > 0 {
		ws.Progress = sum / len(w.Items)
	}
	return ws
}

// ItemProgress gives an item's overall percentage (copy weighs most).
func ItemProgress(it model.WaveItem) int {
	if it.Status == model.StatusDone {
		return 100
	}
	weights := map[string]int{engine.StepCheck: 2, engine.StepShutdown: 8, engine.StepCopy: 70, engine.StepRestart: 5, engine.StepPrepare: 12, engine.StepStart: 5}
	total, got := 0, 0
	for _, st := range it.Steps {
		wt := weights[st.Name]
		total += wt
		switch st.Status {
		case model.StatusDone, model.StatusSkipped:
			got += wt
		case model.StatusRunning:
			got += wt * st.Progress / 100
		}
	}
	if total == 0 {
		return 0
	}
	return got * 100 / total
}

func (s *Server) listWaves(w http.ResponseWriter, r *http.Request) {
	var out []WaveSummary
	s.st.View(func(st *store.State) {
		for _, wv := range st.Waves {
			out = append(out, Summarize(wv))
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	if out == nil {
		out = []WaveSummary{}
	}
	writeJSON(w, 200, out)
}

func (s *Server) getWave(w http.ResponseWriter, r *http.Request) {
	var wave *model.Wave
	s.st.View(func(st *store.State) {
		for _, x := range st.Waves {
			if x.ID == r.PathValue("id") {
				c := x.Clone()
				wave = &c
			}
		}
	})
	if wave == nil {
		writeErr(w, 404, errors.New("vague introuvable"))
		return
	}
	type itemView struct {
		model.WaveItem
		Progress int `json:"progress"`
	}
	items := make([]itemView, len(wave.Items))
	for i, it := range wave.Items {
		items[i] = itemView{it, ItemProgress(it)}
	}
	writeJSON(w, 200, map[string]any{"wave": wave, "summary": Summarize(*wave), "items": items})
}

// CreateWaveRequest is the body of POST /api/waves.
type CreateWaveRequest struct {
	Name        string `json:"name"`
	Mode        string `json:"mode"`
	ForceOff    bool   `json:"force_off"`
	Parallelism int    `json:"parallelism"`
	Items       []struct {
		VMID    string `json:"vm_id"`
		Node    string `json:"node"`
		Storage string `json:"storage"`
	} `json:"items"`
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) createWave(w http.ResponseWriter, r *http.Request) {
	var req CreateWaveRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, err)
		return
	}
	if req.Mode != model.ModeTest && req.Mode != model.ModeCutover {
		writeErr(w, 400, errors.New("mode invalide"))
		return
	}
	if len(req.Items) == 0 {
		writeErr(w, 400, errors.New("aucune VM sélectionnée"))
		return
	}
	if req.Parallelism < 1 || req.Parallelism > 8 {
		req.Parallelism = 1
	}
	ctx := r.Context()
	tgt, err := s.be().Target(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	nodes := map[string]NodeInfo{}
	for _, n := range tgt.Nodes {
		nodes[n.Name] = n
	}
	taken := map[int]bool{}
	for _, id := range tgt.Taken {
		taken[id] = true
	}
	var maps model.Mappings
	var manual map[string][]model.NIC
	s.st.View(func(st *store.State) {
		maps, manual = st.Mappings, st.ManualIP
		for _, wv := range st.Waves { // ids promised to waves not run yet
			for _, it := range wv.Items {
				if it.Status != model.StatusDone {
					taken[it.VMID] = true
				}
			}
		}
	})
	wave := model.Wave{ID: newID(), Name: strings.TrimSpace(req.Name), Mode: req.Mode, ForceOff: req.ForceOff,
		Parallelism: req.Parallelism, Status: model.StatusPending, Created: time.Now()}
	if wave.Name == "" {
		wave.Name = "Vague du " + wave.Created.Format("02/01 15:04")
	}
	var problems []string
	next := tgt.NextID
	for _, ri := range req.Items {
		vm, ok, err := s.findVM(ctx, ri.VMID)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		if !ok {
			problems = append(problems, ri.VMID+" : VM inconnue")
			continue
		}
		vm = withManual(vm, manual)
		if is := model.Check(vm); model.Blocked(is) {
			for _, i := range is {
				if i.Severity == model.SevBlock {
					problems = append(problems, vm.Name+" : "+i.Message)
				}
			}
			continue
		}
		node, ok := nodes[ri.Node]
		if !ok || !node.Online {
			problems = append(problems, vm.Name+" : nœud cible "+ri.Node+" indisponible")
			continue
		}
		storage := ri.Storage
		if storage == "" && len(vm.Disks) > 0 {
			storage = maps.Datastores[vm.Disks[0].Datastore]
		}
		if storage == "" {
			problems = append(problems, vm.Name+" : aucun stockage cible")
			continue
		}
		for _, n := range vm.NICs {
			if t, ok := maps.Networks[n.PortGroup]; !ok || t.Bridge == "" {
				problems = append(problems, fmt.Sprintf("%s : réseau %q sans correspondance", vm.Name, n.PortGroup))
			}
		}
		for taken[next] {
			next++
		}
		taken[next] = true
		wave.Items = append(wave.Items, model.WaveItem{VM: vm, TargetNode: ri.Node, Storage: storage, VMID: next, Status: model.StatusPending, Steps: engine.StepsFor(req.Mode)})
	}
	if len(problems) > 0 {
		writeJSON(w, 422, map[string]any{"error": "La vague ne peut pas être créée", "problems": problems})
		return
	}
	if err := s.st.Update(func(st *store.State) error { st.Waves = append(st.Waves, wave); return nil }); err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 201, Summarize(wave))
}

func (s *Server) startWave(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	found := false
	s.st.View(func(st *store.State) {
		for _, x := range st.Waves {
			found = found || x.ID == id
		}
	})
	if !found {
		writeErr(w, 404, errors.New("vague introuvable"))
		return
	}
	if err := s.be().Engine().Start(id); err != nil {
		writeErr(w, 409, err)
		return
	}
	writeJSON(w, 202, map[string]bool{"ok": true})
}

func (s *Server) cancelWave(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]bool{"cancelled": s.be().Engine().Cancel(r.PathValue("id"))})
}

func (s *Server) bootCopy(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	var it *model.WaveItem
	s.st.View(func(st *store.State) {
		for _, x := range st.Waves {
			if x.ID == r.PathValue("id") && idx >= 0 && idx < len(x.Items) {
				c := x.Clone().Items[idx]
				it = &c
			}
		}
	})
	if it == nil || it.Status != model.StatusDone {
		writeErr(w, 409, errors.New("la copie n'est pas prête"))
		return
	}
	if err := s.be().Engine().Tgt.StartVM(r.Context(), it.TargetNode, it.VMID); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- settings

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	red := s.cfg.Redacted()
	s.mu.RUnlock()
	red.UI.PasswordHash = ""
	writeJSON(w, 200, red)
}

const masked = "********"

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in config.Config
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err)
		return
	}
	if s.be().Engine().Running() > 0 {
		writeErr(w, 409, errors.New("une vague est en cours : attendez la fin avant de changer les connexions"))
		return
	}
	s.mu.Lock()
	old := s.cfg
	nc := *old
	nc.VCenter = in.VCenter
	if in.VCenter.Password == masked || in.VCenter.Password == "" {
		nc.VCenter.Password = old.VCenter.Password
	}
	nc.Proxmox = in.Proxmox
	if in.Proxmox.Secret == masked || in.Proxmox.Secret == "" {
		nc.Proxmox.Secret = old.Proxmox.Secret
	}
	nc.ESXiHosts = map[string]config.Cred{}
	for h, c := range in.ESXiHosts {
		if c.Password == masked || c.Password == "" {
			c.Password = old.ESXiHosts[h].Password
		}
		nc.ESXiHosts[h] = c
	}
	if err := nc.Save(s.cfgPath); err != nil {
		s.mu.Unlock()
		writeErr(w, 500, err)
		return
	}
	s.cfg = &nc
	if !nc.Demo {
		s.backend = s.NewBackend(&nc)
		s.inv = nil
	}
	s.mu.Unlock()
	s.getSettings(w, r)
}

func (s *Server) checkSettings(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	writeJSON(w, 200, s.be().Check(ctx))
}
