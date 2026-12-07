package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"migratev2p/internal/config"
	"migratev2p/internal/demo"
	"migratev2p/internal/model"
	"migratev2p/internal/store"
)

func newTestServer(t *testing.T, cfg *config.Config) (*Server, http.Handler, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Demo = true
	var be *DemoBackend
	s := NewServer(cfg, filepath.Join(dir, "c.json"), st, fstest.MapFS{"index.html": {Data: []byte("ok")}}, func(*config.Config) Backend {
		be = NewDemo(st)
		return be
	})
	return s, s.Handler(), st
}

func do(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func mapAll(t *testing.T, h http.Handler) {
	m := model.Mappings{
		Networks:   map[string]model.NetTarget{"PG-Serveurs": {Bridge: "vmbr0", VLAN: 20}, "PG-Stockage": {Bridge: "vmbr0", VLAN: 30}, "PG-Infra": {Bridge: "vmbr0", VLAN: 10}},
		Hosts:      map[string]string{"esxi-01": "pve3"},
		Datastores: map[string]string{"DS-SSD-01": "local-lvm"},
	}
	if w := do(t, h, "PUT", "/api/mappings", m); w.Code != 200 {
		t.Fatalf("mappings: %d %s", w.Code, w.Body)
	}
}

func TestCreateWaveAllocatesFreeVMIDs(t *testing.T) {
	_, h, _ := newTestServer(t, config.Default())
	mapAll(t, h)
	req := map[string]any{"mode": "test", "items": []map[string]string{{"vm_id": "vm-101", "node": "pve3"}, {"vm_id": "vm-102", "node": "pve3"}}}
	w := do(t, h, "POST", "/api/waves", req)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var sum WaveSummary
	_ = json.Unmarshal(w.Body.Bytes(), &sum)
	g := do(t, h, "GET", "/api/waves/"+sum.ID, nil)
	var d struct {
		Wave model.Wave `json:"wave"`
	}
	_ = json.Unmarshal(g.Body.Bytes(), &d)
	if d.Wave.Items[0].VMID != 103 || d.Wave.Items[1].VMID != 104 || d.Wave.Items[0].Storage != "local-lvm" {
		t.Fatalf("bad allocation: %+v", d.Wave.Items)
	}
	// a second wave must not reuse ids promised to the first one
	w = do(t, h, "POST", "/api/waves", map[string]any{"mode": "test", "items": []map[string]string{{"vm_id": "vm-103", "node": "pve3"}}})
	_ = json.Unmarshal(w.Body.Bytes(), &sum)
	g = do(t, h, "GET", "/api/waves/"+sum.ID, nil)
	_ = json.Unmarshal(g.Body.Bytes(), &d)
	if d.Wave.Items[0].VMID != 105 {
		t.Fatalf("got %d want 105", d.Wave.Items[0].VMID)
	}
}

func TestCreateWaveRejectsBlockedAndUnmapped(t *testing.T) {
	_, h, _ := newTestServer(t, config.Default())
	// no mappings yet + vm-104 has no VMware Tools (no IP) + vm-105 has a snapshot
	w := do(t, h, "POST", "/api/waves", map[string]any{"mode": "test", "items": []map[string]string{
		{"vm_id": "vm-101", "node": "pve3", "storage": "local-lvm"}, {"vm_id": "vm-104", "node": "pve3"}, {"vm_id": "vm-105", "node": "pve3"}}})
	if w.Code != 422 {
		t.Fatalf("want 422, got %d", w.Code)
	}
	var body struct {
		Problems []string `json:"problems"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if len(body.Problems) < 3 {
		t.Fatalf("problems: %v", body.Problems)
	}
}

func TestManualIPUnblocksVM(t *testing.T) {
	_, h, _ := newTestServer(t, config.Default())
	mapAll(t, h)
	bad := []model.NIC{{MAC: "00:50:56:a1:12:05", IPs: []model.IPAddr{{Address: "not-an-ip", Prefix: 24}}}}
	if w := do(t, h, "PUT", "/api/vms/vm-104/network", bad); w.Code != 400 {
		t.Fatalf("want 400, got %d", w.Code)
	}
	good := []model.NIC{{MAC: "00:50:56:a1:12:05", IPs: []model.IPAddr{{Address: "10.10.20.40", Prefix: 24}}, Gateway: "10.10.20.1"}}
	if w := do(t, h, "PUT", "/api/vms/vm-104/network", good); w.Code != 200 {
		t.Fatalf("manual ip: %d %s", w.Code, w.Body)
	}
	_ = do(t, h, "PUT", "/api/mappings", model.Mappings{Networks: map[string]model.NetTarget{"PG-Serveurs": {Bridge: "vmbr0"}}, Datastores: map[string]string{"DS-HDD-01": "local-lvm"}})
	w := do(t, h, "POST", "/api/waves", map[string]any{"mode": "test", "items": []map[string]string{{"vm_id": "vm-104", "node": "pve3"}}})
	if w.Code != 201 {
		t.Fatalf("want 201 after manual IP, got %d %s", w.Code, w.Body)
	}
}

func TestDemoWaveRunsToCompletion(t *testing.T) {
	s, h, _ := newTestServer(t, config.Default())
	s.backend.(*DemoBackend).in.Speed = 200
	_ = demo.Hosts
	mapAll(t, h)
	w := do(t, h, "POST", "/api/waves", map[string]any{"mode": "test", "items": []map[string]string{{"vm_id": "vm-101", "node": "pve3"}}})
	var sum WaveSummary
	_ = json.Unmarshal(w.Body.Bytes(), &sum)
	s.backend.Engine().Poll = time.Millisecond
	if w := do(t, h, "POST", "/api/waves/"+sum.ID+"/start", map[string]any{}); w.Code != 202 {
		t.Fatalf("start: %d", w.Code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		g := do(t, h, "GET", "/api/waves/"+sum.ID, nil)
		var d struct {
			Summary WaveSummary `json:"summary"`
		}
		_ = json.Unmarshal(g.Body.Bytes(), &d)
		if d.Summary.Status == model.StatusDone {
			if d.Summary.Progress != 100 {
				t.Fatalf("progress %d", d.Summary.Progress)
			}
			return
		}
		if d.Summary.Status == model.StatusFailed {
			t.Fatalf("wave failed: %s", g.Body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("wave did not finish")
}

func TestAuthAndCSRF(t *testing.T) {
	cfg := config.Default()
	cfg.UI.User, cfg.UI.PasswordHash = "admin", config.HashPassword("pw")
	_, h, _ := newTestServer(t, cfg)
	if w := do(t, h, "GET", "/api/status", nil); w.Code != 401 {
		t.Fatalf("want 401, got %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/api/waves", bytes.NewReader([]byte("mode=test")))
	r.SetBasicAuth("admin", "pw")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("form post must be refused, got %d", w.Code)
	}
}

func TestSettingsNeverReturnSecrets(t *testing.T) {
	cfg := config.Default()
	cfg.VCenter.Password, cfg.Proxmox.Secret = "vc-secret", "pve-secret"
	cfg.ESXiHosts["esxi-01"] = config.Cred{User: "root", Password: "esxi-secret"}
	_, h, _ := newTestServer(t, cfg)
	body := do(t, h, "GET", "/api/settings", nil).Body.String()
	for _, s := range []string{"vc-secret", "pve-secret", "esxi-secret"} {
		if bytes.Contains([]byte(body), []byte(s)) {
			t.Fatalf("secret %q leaked", s)
		}
	}
}

type countingBackend struct {
	*DemoBackend
	mu    sync.Mutex
	calls int
}

func (c *countingBackend) Inventory(ctx context.Context) ([]HostInventory, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	return c.DemoBackend.Inventory(ctx)
}

func TestConcurrentInventoryLoadsOnce(t *testing.T) {
	s, h, st := newTestServer(t, config.Default())
	cb := &countingBackend{DemoBackend: NewDemo(st)}
	s.backend = cb
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); do(t, h, "GET", "/api/inventory", nil) }()
	}
	wg.Wait()
	if cb.calls != 1 {
		t.Fatalf("vCenter read %d times, want 1", cb.calls)
	}
}
