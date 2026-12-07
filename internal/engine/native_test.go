package engine

import (
	"testing"

	"migratev2p/internal/model"
	"migratev2p/internal/proxmox"
)

func TestBuildCreateParamsTestMode(t *testing.T) {
	meta := proxmox.ImportMetadata{
		CreateArgs: map[string]any{"ostype": "l26", "cores": 2, "memory": 4096, "net0": "vmxnet3=00:50:56:a1:12:01,bridge=vmbr0"},
		Disks:      map[string]proxmox.ImportDisk{"scsi0": {VolID: "mv2p-esxi-01:ha-datacenter/DS/srv/srv.vmdk"}},
	}
	it := model.WaveItem{VMID: 103, Storage: "local-lvm", VM: model.SourceVM{Name: "srv web_01", Firmware: "bios",
		NICs: []model.NIC{{MAC: "00:50:56:a1:12:01", PortGroup: "PG-Serveurs"}}}}
	maps := model.Mappings{Networks: map[string]model.NetTarget{"PG-Serveurs": {Bridge: "vmbr0", VLAN: 20}}}
	p, err := BuildCreateParams(meta, model.Wave{Mode: model.ModeTest}, it, maps)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"vmid": "103", "name": "srv-web-01", "agent": "1", "cores": "2",
		"scsi0": "local-lvm:0,import-from=mv2p-esxi-01:ha-datacenter/DS/srv/srv.vmdk",
		"net0":  "virtio=00:50:56:A1:12:01,bridge=vmbr0,tag=20,link_down=1",
	}
	for k, want := range checks {
		if got := p.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestBuildCreateParamsCutoverLinksNetAndEFI(t *testing.T) {
	meta := proxmox.ImportMetadata{Disks: map[string]proxmox.ImportDisk{"scsi0": {VolID: "v"}}}
	it := model.WaveItem{VMID: 104, Storage: "local-lvm", VM: model.SourceVM{Name: "a", Firmware: "efi",
		NICs: []model.NIC{{MAC: "00:50:56:00:00:01", PortGroup: "PG"}}}}
	p, err := BuildCreateParams(meta, model.Wave{Mode: model.ModeCutover}, it, model.Mappings{Networks: map[string]model.NetTarget{"PG": {Bridge: "vmbr1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Get("net0") != "virtio=00:50:56:00:00:01,bridge=vmbr1" || p.Get("bios") != "ovmf" {
		t.Fatalf("got %v", p)
	}
}

func TestBuildCreateParamsMissingNetworkMapping(t *testing.T) {
	meta := proxmox.ImportMetadata{Disks: map[string]proxmox.ImportDisk{"scsi0": {VolID: "v"}}}
	it := model.WaveItem{VMID: 1, Storage: "s", VM: model.SourceVM{NICs: []model.NIC{{MAC: "m", PortGroup: "Unmapped"}}}}
	if _, err := BuildCreateParams(meta, model.Wave{}, it, model.Mappings{}); err == nil {
		t.Fatal("want error")
	}
}

func TestParseProgress(t *testing.T) {
	if p, ok := ParseProgress("transferred 1.2 GiB of 40.0 GiB (3.00%)"); !ok || p != 3 {
		t.Fatalf("%d %v", p, ok)
	}
	if _, ok := ParseProgress("create full clone"); ok {
		t.Fatal("no pct expected")
	}
}

func TestStorageNameFor(t *testing.T) {
	if got := StorageNameFor("ESXi-01.lab.local"); got != "mv2p-esxi-01-lab-local" {
		t.Fatal(got)
	}
}
