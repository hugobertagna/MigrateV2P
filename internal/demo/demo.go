// Package demo simulates a vCenter and a Proxmox node so MigrateV2P can be
// tried end to end without any infrastructure (flag -demo).
package demo

import (
	"context"
	"fmt"
	"sync"
	"time"

	"migratev2p/internal/model"
)

// Infra is the simulated infrastructure.
type Infra struct {
	mu    sync.Mutex
	power map[string]string
	taken map[int]bool
	// Speed scales simulated durations (1 = about 20 s per 100 GB).
	Speed float64
}

// New returns a fresh simulated environment matching Hugo's lab layout.
func New() *Infra {
	in := &Infra{power: map[string]string{}, taken: map[int]bool{}, Speed: 1}
	for _, id := range []int{100, 101, 102, 500, 998, 999, 9000} {
		in.taken[id] = true
	}
	for _, h := range Hosts() {
		for _, v := range h.VMs {
			in.power[v.ID] = v.PowerState
		}
	}
	return in
}

// Host is a simulated ESXi host.
type Host struct {
	Name string
	VMs  []model.SourceVM
}

func nic(label, mac, pg string, ip string, prefix int, gw string, dns ...string) model.NIC {
	n := model.NIC{Label: label, MAC: mac, PortGroup: pg, Gateway: gw, DNS: dns}
	if ip != "" {
		n.IPs = []model.IPAddr{{Address: ip, Prefix: prefix}}
	}
	return n
}

func disk(ds, vm string, gb int, suffix string) model.Disk {
	return model.Disk{Label: "Hard disk", SizeGB: gb, Datastore: ds, Path: fmt.Sprintf("[%s] %s/%s%s.vmdk", ds, vm, vm, suffix)}
}

func vm(id, name, host, guest string, on bool, cpu, memGB int, tools bool, disks []model.Disk, nics ...model.NIC) model.SourceVM {
	ps := "POWERED_OFF"
	if on {
		ps = "POWERED_ON"
	}
	v := model.SourceVM{ID: id, Name: name, Host: host, Datacenter: "Datacenter", GuestOS: guest, OSFamily: model.OSFamilyOf(guest),
		PowerState: ps, CPU: cpu, MemoryMB: memGB * 1024, Firmware: "bios", Disks: disks, NICs: nics, ToolsRunning: tools}
	if !tools {
		for i := range v.NICs {
			v.NICs[i].IPs, v.NICs[i].Gateway, v.NICs[i].DNS = nil, "", nil
		}
	}
	return v
}

// Hosts returns the simulated inventory.
func Hosts() []Host {
	dns := "10.10.10.5"
	h1 := Host{Name: "esxi-01", VMs: []model.SourceVM{
		vm("vm-101", "srv-web-01", "esxi-01", "UBUNTU_64", true, 2, 4, true, []model.Disk{disk("DS-SSD-01", "srv-web-01", 40, "")},
			nic("Network adapter 1", "00:50:56:a1:12:01", "PG-Serveurs", "10.10.20.11", 24, "10.10.20.1", dns)),
		vm("vm-102", "srv-db-01", "esxi-01", "DEBIAN_12_64", true, 4, 16, true, []model.Disk{disk("DS-SSD-01", "srv-db-01", 60, ""), disk("DS-SSD-01", "srv-db-01", 240, "_1")},
			nic("Network adapter 1", "00:50:56:a1:12:02", "PG-Serveurs", "10.10.20.21", 24, "10.10.20.1", dns),
			nic("Network adapter 2", "00:50:56:a1:12:03", "PG-Stockage", "10.10.30.21", 24, "")),
		vm("vm-103", "srv-ad-01", "esxi-01", "WINDOWS_2022_SERVER_64", true, 2, 8, true, []model.Disk{disk("DS-SSD-01", "srv-ad-01", 80, "")},
			nic("Network adapter 1", "00:50:56:a1:12:04", "PG-Infra", "10.10.10.5", 24, "10.10.10.1", "127.0.0.1")),
		vm("vm-104", "srv-files-01", "esxi-01", "WINDOWS_2019_SERVER_64", true, 2, 4, false, []model.Disk{disk("DS-HDD-01", "srv-files-01", 500, "")},
			nic("Network adapter 1", "00:50:56:a1:12:05", "PG-Serveurs", "", 0, "")),
		func() model.SourceVM {
			v := vm("vm-105", "srv-app-02", "esxi-01", "RHEL_9_64", true, 2, 4, true, []model.Disk{disk("DS-SSD-01", "srv-app-02", 60, "-000001")},
				nic("Network adapter 1", "00:50:56:a1:12:06", "PG-Serveurs", "10.10.20.32", 24, "10.10.20.1", dns))
			v.HasSnapshots = true
			v.GuestOS = "Rocky Linux 9"
			return v
		}(),
	}}
	h2 := Host{Name: "esxi-02", VMs: []model.SourceVM{
		vm("vm-201", "srv-mail-01", "esxi-02", "DEBIAN_12_64", true, 2, 8, true, []model.Disk{disk("DS-SSD-02", "srv-mail-01", 120, "")},
			nic("Network adapter 1", "00:50:56:a2:20:01", "PG-DMZ", "10.10.40.10", 24, "10.10.40.1", dns)),
		vm("vm-202", "srv-monitor-01", "esxi-02", "UBUNTU_64", true, 2, 4, true, []model.Disk{disk("DS-SSD-02", "srv-monitor-01", 50, "")},
			nic("Network adapter 1", "00:50:56:a2:20:02", "PG-Infra", "10.10.10.20", 24, "10.10.10.1", dns)),
		vm("vm-203", "srv-proxy-01", "esxi-02", "DEBIAN_11_64", false, 1, 2, false, []model.Disk{disk("DS-SSD-02", "srv-proxy-01", 20, "")},
			nic("Network adapter 1", "00:50:56:a2:20:03", "PG-DMZ", "", 0, "")),
	}}
	h3 := Host{Name: "esxi-03", VMs: []model.SourceVM{
		vm("vm-301", "srv-backup-01", "esxi-03", "WINDOWS_2022_SERVER_64", true, 4, 8, true, []model.Disk{disk("DS-HDD-03", "srv-backup-01", 200, "")},
			nic("Network adapter 1", "00:50:56:a3:30:01", "PG-Stockage", "10.10.30.50", 24, "10.10.30.1", dns)),
	}}
	return []Host{h1, h2, h3}
}

func (in *Infra) sleep(ctx context.Context, d time.Duration) error {
	d = time.Duration(float64(d) / in.Speed)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// PowerState implements engine.Source.
func (in *Infra) PowerState(_ context.Context, id string) (string, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.power[id], nil
}

// GuestShutdown implements engine.Source.
func (in *Infra) GuestShutdown(ctx context.Context, id string) error {
	go func() {
		_ = in.sleep(context.Background(), 2*time.Second)
		in.mu.Lock()
		in.power[id] = "POWERED_OFF"
		in.mu.Unlock()
	}()
	return nil
}

// PowerOff implements engine.Source.
func (in *Infra) PowerOff(_ context.Context, id string) error {
	in.mu.Lock()
	in.power[id] = "POWERED_OFF"
	in.mu.Unlock()
	return nil
}

// PowerOn implements engine.Source.
func (in *Infra) PowerOn(_ context.Context, id string) error {
	in.mu.Lock()
	in.power[id] = "POWERED_ON"
	in.mu.Unlock()
	return nil
}

// ExistingVMIDs implements engine.Target.
func (in *Infra) ExistingVMIDs(context.Context) (map[int]bool, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	m := make(map[int]bool, len(in.taken))
	for k := range in.taken {
		m[k] = true
	}
	return m, nil
}

// NextID implements engine.Target.
func (in *Infra) NextID(context.Context) (int, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	for id := 100; ; id++ {
		if !in.taken[id] {
			return id, nil
		}
	}
}

// StartVM implements engine.Target.
func (in *Infra) StartVM(ctx context.Context, _ string, _ int) error {
	return in.sleep(ctx, 2*time.Second)
}

// Copy implements engine.Transfer (simulated qemu-img progress).
func (in *Infra) Copy(ctx context.Context, _ model.Wave, it model.WaveItem, progress func(int, string)) ([]string, error) {
	in.mu.Lock()
	in.taken[it.VMID] = true
	in.mu.Unlock()
	total := it.VM.TotalDiskGB()
	steps := 20
	per := time.Duration(total) * 200 * time.Millisecond / time.Duration(steps)
	for i := 1; i <= steps; i++ {
		if err := in.sleep(ctx, per); err != nil {
			return nil, err
		}
		pct := i * 100 / steps
		done := float64(total) * float64(pct) / 100
		progress(pct, fmt.Sprintf("transferred %.1f GiB of %d.0 GiB (%d.00%%)", done, total, pct))
	}
	var disks []string
	for i := range it.VM.Disks {
		disks = append(disks, fmt.Sprintf("%s:vm-%d-disk-%d", it.Storage, it.VMID, i))
	}
	return disks, nil
}

// Prepare implements engine.Preparer.
func (in *Infra) Prepare(ctx context.Context, it model.WaveItem, disks []string, log func(string)) error {
	switch it.VM.OSFamily {
	case model.OSWindows:
		log("Nœud " + it.TargetNode + " : virt-v2v-in-place (pilotes VirtIO)")
		if err := in.sleep(ctx, 3*time.Second); err != nil {
			return err
		}
		log("Nœud " + it.TargetNode + " : virt-customize (script réseau au 1er démarrage)")
	case model.OSLinux:
		log("Nœud " + it.TargetNode + " : virt-customize (config réseau liée aux MAC)")
	}
	if err := in.sleep(ctx, 2*time.Second); err != nil {
		return err
	}
	log(fmt.Sprintf("Configuration réseau écrite dans la copie (%d disque(s))", len(disks)))
	return nil
}
