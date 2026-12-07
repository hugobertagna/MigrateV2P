package api

import (
	"context"
	"sort"

	"migratev2p/internal/demo"
	"migratev2p/internal/engine"
	"migratev2p/internal/proxmox"
	"migratev2p/internal/store"
)

// DemoBackend runs against simulated infrastructure.
type DemoBackend struct {
	in  *demo.Infra
	eng *engine.Engine
}

// NewDemo builds the demo backend.
func NewDemo(st *store.Store) *DemoBackend {
	in := demo.New()
	return &DemoBackend{in: in, eng: &engine.Engine{Store: st, Src: in, Tgt: in, Xfer: in, Prep: in}}
}

// Name implements Backend.
func (d *DemoBackend) Name() string { return "vcenter.demo" }

// Engine implements Backend.
func (d *DemoBackend) Engine() *engine.Engine { return d.eng }

// Inventory implements Backend.
func (d *DemoBackend) Inventory(ctx context.Context) ([]HostInventory, error) {
	var out []HostInventory
	for _, h := range demo.Hosts() {
		hi := HostInventory{Name: h.Name, Datacenter: "Datacenter"}
		for _, v := range h.VMs {
			v.PowerState, _ = d.in.PowerState(ctx, v.ID)
			hi.VMs = append(hi.VMs, v)
		}
		out = append(out, hi)
	}
	return out, nil
}

// Target implements Backend.
func (d *DemoBackend) Target(ctx context.Context) (TargetInfo, error) {
	taken, _ := d.in.ExistingVMIDs(ctx)
	next, _ := d.in.NextID(ctx)
	t := TargetInfo{NextID: next, Nodes: []NodeInfo{{
		Name: "pve3", Online: true, Bridges: []string{"vmbr0", "vmbr1"},
		Storages: []proxmox.Storage{
			{Name: "local-lvm", Type: "lvmthin", Content: "images,rootdir", Avail: 1_400_000_000_000, Active: 1},
			{Name: "localnetwork", Type: "dir", Content: "images", Avail: 3_800_000_000_000, Active: 1},
		},
	}}}
	for id := range taken {
		t.Taken = append(t.Taken, id)
	}
	sort.Ints(t.Taken)
	return t, nil
}

// Check implements Backend.
func (d *DemoBackend) Check(context.Context) map[string]ConnStatus {
	return map[string]ConnStatus{
		"vcenter": {true, "Démo : 3 hôtes ESXi simulés"},
		"proxmox": {true, "Démo : nœud pve3 simulé"},
	}
}
