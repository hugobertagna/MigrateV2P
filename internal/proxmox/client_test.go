package proxmox

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestAuthHeaderAndNodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!mv=s3cr3t" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"data":[{"node":"pve3","status":"online"},{"node":"pve1","status":"online"}]}`))
	}))
	defer srv.Close()
	ns, err := New(srv.URL, "root@pam!mv", "s3cr3t", false).Nodes(context.Background())
	if err != nil || len(ns) != 2 || ns[0].Name != "pve1" {
		t.Fatalf("%v %+v", err, ns)
	}
}

func TestAllocateVMIDsSkipsTaken(t *testing.T) {
	taken := map[int]bool{100: true, 101: true, 102: true, 103: true, 500: true}
	got := AllocateVMIDs(103, 3, taken)
	want := []int{104, 105, 106}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestFindVMXVolume(t *testing.T) {
	vols := []string{"esxi-01:ha-datacenter/DS-SSD-01/srv-db-01/srv-db-01.vmx", "esxi-01:ha-datacenter/DS-SSD-01/srv-web-01/srv-web-01.vmx"}
	v, ok := FindVMXVolume(vols, "DS-SSD-01", "srv-web-01")
	if !ok || v != vols[1] {
		t.Fatalf("got %q", v)
	}
	if _, ok := FindVMXVolume(vols, "DS-SSD-01", "srv-web"); ok {
		t.Fatal("must not match a prefix")
	}
}

func TestEnsureESXiStorageCreatesOnlyWhenMissing(t *testing.T) {
	var posted url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Write([]byte(`{"data":[{"storage":"local"},{"storage":"esxi-02"}]}`))
		case http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			posted, _ = url.ParseQuery(string(b))
			w.Write([]byte(`{"data":null}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "t", "s", false)
	created, err := c.EnsureESXiStorage(context.Background(), "esxi-02", "esxi-02", "root", "pw", true)
	if err != nil || created || posted != nil {
		t.Fatal("existing storage must not be recreated")
	}
	created, err = c.EnsureESXiStorage(context.Background(), "esxi-01", "esxi-01", "root", "pw", true)
	if err != nil || !created || posted.Get("type") != "esxi" || posted.Get("skip-cert-verification") != "1" {
		t.Fatalf("bad create: %v %v", err, posted)
	}
}

func TestWaitTaskFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api2/json/nodes/pve3/tasks/UPID:x/status" {
			w.Write([]byte(`{"data":{"status":"stopped","exitstatus":"unable to create image"}}`))
			return
		}
		w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "t", "s", false)
	c.PollEvery = time.Millisecond
	if err := c.WaitTask(context.Background(), "pve3", "UPID:x", nil); err == nil {
		t.Fatal("want error")
	}
}
