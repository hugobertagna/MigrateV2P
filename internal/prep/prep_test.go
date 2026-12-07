package prep

import (
	"context"
	"strings"
	"testing"

	"migratev2p/internal/model"
)

type rec struct{ cmds []string }

func (r *rec) Run(_ context.Context, host, cmd, stdin string) (string, error) {
	r.cmds = append(r.cmds, host+"> "+cmd)
	if strings.HasPrefix(cmd, "pvesm path ") {
		return "/dev/pve/" + strings.Split(strings.TrimPrefix(cmd, "pvesm path "), ":")[1] + "\n", nil
	}
	return "", nil
}

func TestLinuxPrepareRunsOnCopyOnly(t *testing.T) {
	r := &rec{}
	p := Preparer{R: r, HostFor: func(n string) string { return n + ".lan" }}
	it := model.WaveItem{VMID: 103, TargetNode: "pve3", VM: model.SourceVM{OSFamily: model.OSLinux,
		NICs: []model.NIC{{MAC: "00:50:56:a1:12:01", IPs: []model.IPAddr{{Address: "10.10.20.11", Prefix: 24}}}}}}
	if err := p.Prepare(context.Background(), it, []string{"local-lvm:vm-103-disk-0"}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(r.cmds, "\n")
	if !strings.Contains(all, "pve3.lan> virt-customize -a /dev/pve/vm-103-disk-0 --run /tmp/migratev2p-103.sh") {
		t.Fatalf("bad commands:\n%s", all)
	}
}

func TestWindowsCommandsInjectVirtIO(t *testing.T) {
	it := model.WaveItem{VMID: 105, VM: model.SourceVM{OSFamily: model.OSWindows}}
	cmds, files, err := Commands(it, []string{"/dev/pve/vm-105-disk-0"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmds[0], "virt-v2v-in-place -i disk /dev/pve/vm-105-disk-0") || files["/tmp/migratev2p-105.ps1"] == "" {
		t.Fatalf("%v", cmds)
	}
}

func TestRejectsUnsafeVolume(t *testing.T) {
	p := Preparer{R: &rec{}, HostFor: func(n string) string { return n }}
	it := model.WaveItem{VM: model.SourceVM{OSFamily: model.OSLinux}}
	if err := p.Prepare(context.Background(), it, []string{"x; rm -rf /"}, func(string) {}); err == nil {
		t.Fatal("want error")
	}
}

func TestUnknownIPsLeaveNetworkUntouched(t *testing.T) {
	r := &rec{}
	p := Preparer{R: r, HostFor: func(n string) string { return n }}
	it := model.WaveItem{VMID: 106, TargetNode: "pve3", VM: model.SourceVM{OSFamily: model.OSLinux, NICs: []model.NIC{{MAC: "00:50:56:a1:12:09"}}}}
	if err := p.Prepare(context.Background(), it, []string{"local-lvm:vm-106-disk-0"}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if len(r.cmds) != 0 {
		t.Fatalf("no command expected on the node, got %v", r.cmds)
	}
	cmds, _, _ := Commands(model.WaveItem{VMID: 107, VM: model.SourceVM{OSFamily: model.OSWindows, NICs: []model.NIC{{MAC: "m"}}}}, []string{"/dev/pve/vm-107-disk-0"})
	if len(cmds) != 1 || !strings.Contains(cmds[0], "virt-v2v-in-place") {
		t.Fatalf("windows without IP: only VirtIO injection expected, got %v", cmds)
	}
}
