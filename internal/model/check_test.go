package model

import "testing"

func codes(is []Issue) map[string]bool {
	m := map[string]bool{}
	for _, i := range is {
		m[i.Code] = true
	}
	return m
}

func TestCheckUnknownIPOnlyWarns(t *testing.T) {
	vm := SourceVM{OSFamily: OSLinux, NICs: []NIC{{MAC: "00:50:56:00:00:01"}}}
	is := Check(vm)
	if !codes(is)["no_ip"] || Blocked(is) {
		t.Fatalf("want non-blocking no_ip, got %+v", is)
	}
}

func TestCheckManualIPUnblocks(t *testing.T) {
	vm := SourceVM{OSFamily: OSLinux, NICs: []NIC{{MAC: "m", IPs: []IPAddr{{Address: "10.0.0.2", Prefix: 24}}, Manual: true}}}
	if Blocked(Check(vm)) {
		t.Fatal("manual IP should unblock")
	}
}

func TestCheckSnapshotsBlocks(t *testing.T) {
	vm := SourceVM{OSFamily: OSLinux, HasSnapshots: true}
	if !codes(Check(vm))["snapshots"] || !Blocked(Check(vm)) {
		t.Fatal("snapshots must block")
	}
}

func TestCheckWindowsWarnsOnly(t *testing.T) {
	vm := SourceVM{OSFamily: OSWindows, NICs: []NIC{{IPs: []IPAddr{{Address: "10.0.0.5", Prefix: 24}}}}}
	is := Check(vm)
	if !codes(is)["windows_virtio"] || Blocked(is) {
		t.Fatalf("got %+v", is)
	}
}

func TestOSFamilyOf(t *testing.T) {
	cases := map[string]string{"WINDOWS_9_SERVER_64": OSWindows, "UBUNTU_64": OSLinux, "DEBIAN_12_64": OSLinux, "RHEL_9_64": OSLinux, "": OSOther, "FREEBSD_64": OSOther}
	for in, want := range cases {
		if got := OSFamilyOf(in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}
