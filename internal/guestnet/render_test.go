package guestnet

import (
	"strings"
	"testing"

	"migratev2p/internal/model"
)

var dbNICs = []model.NIC{
	{MAC: "00:50:56:a1:12:02", IPs: []model.IPAddr{{Address: "10.10.20.21", Prefix: 24}}, Gateway: "10.10.20.1", DNS: []string{"10.10.10.5"}},
	{MAC: "00:50:56:a1:12:03", IPs: []model.IPAddr{{Address: "10.10.30.21", Prefix: 24}}},
}

func TestNetplanMatchesMACAndKeepsIPs(t *testing.T) {
	got := Netplan(dbNICs)
	for _, want := range []string{
		`macaddress: "00:50:56:a1:12:02"`, `- "10.10.20.21/24"`, `via: "10.10.20.1"`, `addresses: ["10.10.10.5"]`,
		`macaddress: "00:50:56:a1:12:03"`, `- "10.10.30.21/24"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("netplan missing %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "via:") != 1 {
		t.Error("only the first NIC has a gateway")
	}
}

func TestNMKeyfile(t *testing.T) {
	got := NMKeyfile(0, dbNICs[0])
	for _, want := range []string{"mac-address=00:50:56:A1:12:02", "method=manual", "address1=10.10.20.21/24", "gateway=10.10.20.1", "dns=10.10.10.5;"} {
		if !strings.Contains(got, want) {
			t.Errorf("keyfile missing %q:\n%s", want, got)
		}
	}
}

func TestIfupdownUsesPinnedNames(t *testing.T) {
	got := Ifupdown(dbNICs)
	if !strings.Contains(got, "iface net0 inet static\n    address 10.10.20.21/24\n    gateway 10.10.20.1") || !strings.Contains(got, "iface net1 inet static") {
		t.Fatalf("bad ifupdown:\n%s", got)
	}
	if !strings.Contains(LinkFile(1, dbNICs[1]), "MACAddress=00:50:56:a1:12:03\n\n[Link]\nName=net1") {
		t.Fatal("bad link file")
	}
}

func TestLinuxScriptBacksUpAndCoversStacks(t *testing.T) {
	s := LinuxScript(dbNICs)
	for _, want := range []string{"/root/migratev2p-backup", "01-migratev2p.yaml", "migratev2p-net1.nmconnection", "interfaces.migratev2p.bak", "10-migratev2p-net0.link", "exit 3"} {
		if !strings.Contains(s, want) {
			t.Errorf("script missing %q", want)
		}
	}
	if strings.Contains(s, "rm -") {
		t.Error("script must move to backup, never delete")
	}
}

func TestWindowsScript(t *testing.T) {
	s := WindowsScript([]model.NIC{{MAC: "00:50:56:a1:12:04", IPs: []model.IPAddr{{Address: "10.10.10.5", Prefix: 24}}, Gateway: "10.10.10.1", DNS: []string{"127.0.0.1"}}})
	for _, want := range []string{"MacAddress -eq '00-50-56-A1-12-04'", "-IPAddress '10.10.10.5' -PrefixLength 24 -DefaultGateway '10.10.10.1'", "-ServerAddresses '127.0.0.1'", "pnputil /remove-device"} {
		if !strings.Contains(s, want) {
			t.Errorf("ps1 missing %q:\n%s", want, s)
		}
	}
}

func TestValidateRejectsInjection(t *testing.T) {
	bad := []model.NIC{{MAC: "00:50:56:a1:12:04", IPs: []model.IPAddr{{Address: "10.0.0.1'; rm -rf /", Prefix: 24}}}}
	if Validate(bad) == nil {
		t.Fatal("must reject non-IP text")
	}
	if Validate(dbNICs) != nil {
		t.Fatal("valid data rejected")
	}
}
