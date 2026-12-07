package api

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"sync"

	"migratev2p/internal/config"
	"migratev2p/internal/engine"
	"migratev2p/internal/model"
	"migratev2p/internal/prep"
	"migratev2p/internal/proxmox"
	"migratev2p/internal/store"
	"migratev2p/internal/vsphere"
)

// RealBackend talks to a real vCenter and Proxmox cluster.
type RealBackend struct {
	cfg *config.Config
	vs  *vsphere.Client
	pve *proxmox.Client
	eng *engine.Engine
}

// NewReal builds the real backend from the config.
func NewReal(cfg *config.Config, st *store.Store) *RealBackend {
	vs := vsphere.New(cfg.VCenter.URL, cfg.VCenter.User, cfg.VCenter.Password, cfg.VCenter.Insecure)
	pve := proxmox.New(cfg.Proxmox.URL, cfg.Proxmox.TokenID, cfg.Proxmox.Secret, cfg.Proxmox.Insecure)
	hostFor := func(node string) string {
		if h := cfg.Proxmox.SSHHosts[node]; h != "" {
			return h
		}
		if u, err := url.Parse(cfg.Proxmox.URL); err == nil && len(cfg.Proxmox.SSHHosts) == 0 {
			// Single-node setups: reuse the API host for SSH.
			return u.Hostname()
		}
		return node
	}
	user := cfg.Proxmox.SSHUser
	if user == "" {
		user = "root"
	}
	eng := &engine.Engine{
		Store: st,
		Src:   vs,
		Tgt:   engine.PVETarget{C: pve},
		Xfer: engine.NativeImport{C: pve, Cfg: cfg, Maps: func() model.Mappings {
			var m model.Mappings
			st.View(func(s *store.State) { m = s.Mappings })
			return m
		}},
		Prep: prep.Preparer{R: prep.SSHRunner{User: user}, HostFor: hostFor},
	}
	return &RealBackend{cfg: cfg, vs: vs, pve: pve, eng: eng}
}

// Name implements Backend.
func (b *RealBackend) Name() string {
	if u, err := url.Parse(b.cfg.VCenter.URL); err == nil && u.Host != "" {
		return u.Hostname()
	}
	return "vCenter"
}

// Engine implements Backend.
func (b *RealBackend) Engine() *engine.Engine { return b.eng }

// Inventory implements Backend. Hosts are read in parallel (the vSphere
// client caps concurrent requests); an unreadable host is reported, not fatal.
func (b *RealBackend) Inventory(ctx context.Context) ([]HostInventory, error) {
	hosts, err := b.vs.ListHosts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]HostInventory, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Add(1)
		go func(i int, h vsphere.Host) {
			defer wg.Done()
			hi := HostInventory{Name: h.Name}
			if h.State != "" && h.State != "CONNECTED" {
				hi.Error = "hôte " + strings.ToLower(h.State)
			} else if vms, err := b.vs.ListVMs(ctx, h); err != nil {
				hi.Error = err.Error()
			} else {
				hi.VMs = vms
			}
			out[i] = hi
		}(i, h)
	}
	wg.Wait()
	return out, ctx.Err()
}

// Target implements Backend.
func (b *RealBackend) Target(ctx context.Context) (TargetInfo, error) {
	var t TargetInfo
	nodes, err := b.pve.Nodes(ctx)
	if err != nil {
		return t, err
	}
	for _, n := range nodes {
		ni := NodeInfo{Name: n.Name, Online: n.Status == "online"}
		if ni.Online {
			ni.Bridges, _ = b.pve.Bridges(ctx, n.Name)
			ss, _ := b.pve.Storages(ctx, n.Name)
			ni.Storages = proxmox.DiskStorages(ss)
		}
		t.Nodes = append(t.Nodes, ni)
	}
	taken, err := b.pve.ExistingVMIDs(ctx)
	if err != nil {
		return t, err
	}
	for id := range taken {
		t.Taken = append(t.Taken, id)
	}
	sort.Ints(t.Taken)
	t.NextID, err = b.pve.NextID(ctx)
	return t, err
}

// Check implements Backend.
func (b *RealBackend) Check(ctx context.Context) map[string]ConnStatus {
	out := map[string]ConnStatus{}
	if hs, err := b.vs.ListHosts(ctx); err != nil {
		out["vcenter"] = ConnStatus{false, err.Error()}
	} else {
		out["vcenter"] = ConnStatus{true, plural(len(hs), "hôte ESXi", "hôtes ESXi")}
	}
	if ns, err := b.pve.Nodes(ctx); err != nil {
		out["proxmox"] = ConnStatus{false, err.Error()}
	} else {
		out["proxmox"] = ConnStatus{true, plural(len(ns), "nœud", "nœuds")}
	}
	return out
}
