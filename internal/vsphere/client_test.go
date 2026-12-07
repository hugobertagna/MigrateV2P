package vsphere

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func fakeVCenter(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "pw" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`"tok"`))
	})
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("vmware-api-session-id") != "tok" {
				w.WriteHeader(401)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/vcenter/host", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"host":"host-2","name":"esxi-02","connection_state":"CONNECTED"},{"host":"host-1","name":"esxi-01","connection_state":"CONNECTED"}]`))
	}))
	mux.HandleFunc("GET /api/vcenter/vm", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("hosts") != "host-1" {
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`[{"vm":"vm-10","name":"srv-web-01","power_state":"POWERED_ON"}]`))
	}))
	mux.HandleFunc("GET /api/vcenter/vm/vm-10", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"name":"srv-web-01","guest_OS":"UBUNTU_64","power_state":"POWERED_ON","cpu":{"count":2},"memory":{"size_MiB":4096},"boot":{"type":"EFI"},
		"disks":{"2000":{"label":"Hard disk 1","capacity":42949672960,"backing":{"vmdk_file":"[DS-SSD-01] srv-web-01/srv-web-01.vmdk"}}},
		"nics":{"4000":{"label":"Network adapter 1","mac_address":"00:50:56:A1:12:01","backing":{"network":"network-1","network_name":"PG-Serveurs"}}}}`))
	}))
	mux.HandleFunc("GET /api/vcenter/vm/vm-10/tools", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"run_state":"RUNNING"}`))
	}))
	mux.HandleFunc("GET /api/vcenter/vm/vm-10/guest/networking/interfaces", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"mac_address":"00:50:56:a1:12:01","nic":"4000","ip":{"ip_addresses":[{"ip_address":"10.10.20.11","prefix_length":24,"state":"PREFERRED"},{"ip_address":"fe80::1","prefix_length":64,"state":"PREFERRED"}]},"dns":{"ip_addresses":[]}}]`))
	}))
	mux.HandleFunc("GET /api/vcenter/vm/vm-10/guest/networking/routes", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"network":"0.0.0.0","prefix_length":0,"gateway_address":"10.10.20.1","interface_index":0}]`))
	}))
	mux.HandleFunc("GET /api/vcenter/vm/vm-10/guest/networking", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"dns":{"servers":["10.10.10.5"]}}`))
	}))
	return httptest.NewServer(mux)
}

func TestListHostsAndVMs(t *testing.T) {
	srv := fakeVCenter(t)
	defer srv.Close()
	c := New(srv.URL, "admin", "pw", false)
	ctx := context.Background()
	hosts, err := c.ListHosts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if hosts[0].Name != "esxi-01" {
		t.Fatalf("hosts not sorted: %+v", hosts)
	}
	vms, err := c.ListVMs(ctx, hosts[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(vms) != 1 {
		t.Fatalf("got %d vms", len(vms))
	}
	vm := vms[0]
	if vm.Host != "esxi-01" || vm.OSFamily != "linux" || vm.CPU != 2 || vm.MemoryMB != 4096 || vm.Firmware != "efi" {
		t.Fatalf("bad vm: %+v", vm)
	}
	if vm.Disks[0].SizeGB != 40 || vm.Disks[0].Datastore != "DS-SSD-01" {
		t.Fatalf("bad disk: %+v", vm.Disks[0])
	}
	n := vm.NICs[0]
	if n.MAC != "00:50:56:a1:12:01" || n.PortGroup != "PG-Serveurs" {
		t.Fatalf("bad nic: %+v", n)
	}
	if len(n.IPs) != 1 || n.IPs[0].Address != "10.10.20.11" || n.IPs[0].Prefix != 24 {
		t.Fatalf("bad ips (link-local must be dropped): %+v", n.IPs)
	}
	if n.Gateway != "10.10.20.1" || len(n.DNS) != 1 || n.DNS[0] != "10.10.10.5" {
		t.Fatalf("bad gw/dns: %+v", n)
	}
}

func TestWrongPasswordFails(t *testing.T) {
	srv := fakeVCenter(t)
	defer srv.Close()
	_, err := New(srv.URL, "admin", "bad", false).ListHosts(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("want 401, got %v", err)
	}
}

func TestSnapshotDiskDetected(t *testing.T) {
	if !snapshotDisk.MatchString("[ds] vm/vm-000001.vmdk") || snapshotDisk.MatchString("[ds] vm/vm.vmdk") {
		t.Fatal("snapshot regex wrong")
	}
}

func TestSplitDatastorePath(t *testing.T) {
	ds, p := SplitDatastorePath("[DS 1] a/b.vmdk")
	if ds != "DS 1" || p != "a/b.vmdk" {
		t.Fatalf("%q %q", ds, p)
	}
}

// Older vCenter (< 7.0 U2): /api/session answers 500, only /rest works and
// wraps answers in {"value": ...}, keyed collections as [{key, value}] arrays.
func TestLegacyRestFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("<h2>HTTP ERROR 500</h2>"))
	})
	mux.HandleFunc("POST /rest/com/vmware/cis/session", func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "admin" || p != "pw" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"value":"legacytok"}`))
	})
	var powered string
	mux.HandleFunc("/rest/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("vmware-api-session-id") != "legacytok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.URL.Path == "/rest/vcenter/host":
			w.Write([]byte(`{"value":[{"host":"host-9","name":"172.16.52.2","connection_state":"CONNECTED"}]}`))
		case r.URL.Path == "/rest/vcenter/vm" && r.URL.Query().Get("filter.hosts") == "host-9":
			w.Write([]byte(`{"value":[{"vm":"vm-7","name":"test-01","power_state":"POWERED_OFF"}]}`))
		case r.URL.Path == "/rest/vcenter/vm/vm-7":
			w.Write([]byte(`{"value":{"name":"test-01","guest_OS":"DEBIAN_10_64","power_state":"POWERED_OFF","cpu":{"count":1},"memory":{"size_MiB":2048},"boot":{"type":"BIOS"},
			"disks":[{"key":"2000","value":{"label":"Hard disk 1","capacity":10737418240,"backing":{"vmdk_file":"[datastore1] test-01/test-01.vmdk"}}}],
			"nics":[{"key":"4000","value":{"label":"Network adapter 1","mac_address":"00:50:56:aa:bb:cc","backing":{"network_name":"VM Network"}}}]}}`))
		case r.URL.Path == "/rest/vcenter/vm/vm-7/power/start" && r.Method == http.MethodPost:
			powered = "on"
		default:
			w.WriteHeader(404)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL, "admin", "pw", false)
	ctx := context.Background()
	hosts, err := c.ListHosts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	vms, err := c.ListVMs(ctx, hosts[0])
	if err != nil {
		t.Fatal(err)
	}
	vm := vms[0]
	if vm.Name != "test-01" || vm.CPU != 1 || vm.Disks[0].SizeGB != 10 || vm.Disks[0].Datastore != "datastore1" || vm.NICs[0].PortGroup != "VM Network" {
		t.Fatalf("bad legacy vm: %+v", vm)
	}
	if err := c.PowerOn(ctx, "vm-7"); err != nil || powered != "on" {
		t.Fatalf("legacy power on: %v %q", err, powered)
	}
}

func TestLegacyWrongPassword(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	mux.HandleFunc("POST /rest/com/vmware/cis/session", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	_, err := New(srv.URL, "a", "b", false).ListHosts(context.Background())
	if err == nil || !strings.Contains(err.Error(), "identifiants refusés") {
		t.Fatalf("got %v", err)
	}
}

func TestListVMsParallelAndTolerant(t *testing.T) {
	var mu sync.Mutex
	inflight, peak := 0, 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`"tok"`)) })
	mux.HandleFunc("GET /api/vcenter/vm", func(w http.ResponseWriter, r *http.Request) {
		var vms []string
		for i := 0; i < 30; i++ {
			vms = append(vms, fmt.Sprintf(`{"vm":"vm-%d","name":"vm%02d","power_state":"POWERED_OFF"}`, i, i))
		}
		w.Write([]byte("[" + strings.Join(vms, ",") + "]"))
	})
	mux.HandleFunc("GET /api/vcenter/vm/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inflight++
		if inflight > peak {
			peak = inflight
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		inflight--
		mu.Unlock()
		if r.PathValue("id") == "vm-7" {
			w.WriteHeader(500)
			return
		}
		w.Write([]byte(`{"name":"x","guest_OS":"UBUNTU_64","power_state":"POWERED_OFF","cpu":{"count":1},"memory":{"size_MiB":1024},"boot":{"type":"BIOS"},"disks":{},"nics":{}}`))
	})
	mux.HandleFunc("GET /api/vcenter/vm/{id}/tools", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"run_state":"NOT_RUNNING"}`)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	start := time.Now()
	vms, err := New(srv.URL, "a", "b", false).ListVMs(context.Background(), Host{ID: "host-1", Name: "esxi"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vms) != 30 {
		t.Fatalf("got %d vms", len(vms))
	}
	if peak < 2 || peak > MaxParallel {
		t.Fatalf("peak concurrency %d, want 2..%d", peak, MaxParallel)
	}
	if time.Since(start) > 400*time.Millisecond {
		t.Fatalf("too slow: %v (not parallel?)", time.Since(start))
	}
	bad := 0
	for _, v := range vms {
		if v.ReadError != "" {
			bad++
		}
	}
	if bad != 1 {
		t.Fatalf("want exactly one unreadable VM, got %d", bad)
	}
}
