package model

import "strings"

// Issue severities.
const (
	SevBlock = "block"
	SevWarn  = "warn"
)

// Issue is a pre-migration finding on a VM.
type Issue struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// OSFamilyOf derives an OS family from a vSphere guest OS identifier or name.
func OSFamilyOf(guest string) string {
	g := strings.ToLower(guest)
	switch {
	case strings.Contains(g, "windows"):
		return OSWindows
	case g == "":
		return OSOther
	case strings.Contains(g, "linux"), strings.Contains(g, "ubuntu"), strings.Contains(g, "debian"),
		strings.Contains(g, "rhel"), strings.Contains(g, "centos"), strings.Contains(g, "rocky"),
		strings.Contains(g, "alma"), strings.Contains(g, "sles"), strings.Contains(g, "suse"),
		strings.Contains(g, "oracle"), strings.Contains(g, "fedora"):
		return OSLinux
	}
	return OSOther
}

// Check returns the issues found on a VM before migration.
func Check(vm SourceVM) []Issue {
	var out []Issue
	if vm.ReadError != "" {
		return []Issue{{"read_error", SevBlock, "Détails illisibles dans vCenter : " + vm.ReadError}}
	}
	if vm.HasSnapshots {
		out = append(out, Issue{"snapshots", SevBlock, "Snapshot VMware existant : à consolider avant migration"})
	}
	if len(vm.NICs) > 0 && !NICsHaveIP(vm.NICs) {
		msg := "IP inconnues : le réseau de la copie sera laissé tel quel (saisie possible)"
		if !vm.ToolsRunning {
			msg = "VMware Tools absent : IP inconnues, réseau de la copie laissé tel quel (saisie possible)"
		}
		out = append(out, Issue{"no_ip", SevWarn, msg})
	}
	if vm.OSFamily == OSWindows {
		out = append(out, Issue{"windows_virtio", SevWarn, "Pilotes VirtIO injectés hors ligne"})
	}
	if vm.OSFamily == OSOther {
		out = append(out, Issue{"unknown_os", SevWarn, "OS non reconnu : réseau à vérifier après migration"})
	}
	return out
}

// Blocked reports whether any issue blocks the migration.
func Blocked(issues []Issue) bool {
	for _, i := range issues {
		if i.Severity == SevBlock {
			return true
		}
	}
	return false
}

// NICsHaveIP reports whether every NIC has at least one known IP address.
func NICsHaveIP(nics []NIC) bool {
	for _, n := range nics {
		if len(n.IPs) == 0 {
			return false
		}
	}
	return true
}
