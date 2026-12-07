// Package guestnet renders the guest network configuration written into the
// migrated copy, so that each VM keeps its IP addresses on its new VirtIO NICs.
//
// Linux: a shell script run offline inside the copied disk (virt-customize --run).
// It detects the network stack (netplan, NetworkManager, ifupdown), backs up the
// existing configuration inside the copy, and writes a static configuration
// matched on the preserved MAC addresses.
//
// Windows: a PowerShell script run at first boot that applies the static
// configuration to the adapter with the preserved MAC and removes ghost adapters.
package guestnet

import (
	"fmt"
	"net"
	"strings"

	"migratev2p/internal/model"
)

// Validate checks that the NIC data can be rendered safely.
func Validate(nics []model.NIC) error {
	for i, n := range nics {
		if _, err := net.ParseMAC(n.MAC); err != nil {
			return fmt.Errorf("carte %d : MAC invalide %q", i, n.MAC)
		}
		for _, ip := range n.IPs {
			if net.ParseIP(ip.Address) == nil || ip.Prefix < 0 || ip.Prefix > 128 {
				return fmt.Errorf("carte %d : IP invalide %s/%d", i, ip.Address, ip.Prefix)
			}
		}
		if n.Gateway != "" && net.ParseIP(n.Gateway) == nil {
			return fmt.Errorf("carte %d : passerelle invalide %q", i, n.Gateway)
		}
		for _, d := range n.DNS {
			if net.ParseIP(d) == nil {
				return fmt.Errorf("carte %d : DNS invalide %q", i, d)
			}
		}
	}
	return nil
}

func cidrs(n model.NIC) []string {
	out := make([]string, 0, len(n.IPs))
	for _, ip := range n.IPs {
		out = append(out, fmt.Sprintf("%s/%d", ip.Address, ip.Prefix))
	}
	return out
}

// Netplan renders a netplan file matching NICs on their MAC address.
func Netplan(nics []model.NIC) string {
	var b strings.Builder
	b.WriteString("# Généré par MigrateV2P\nnetwork:\n  version: 2\n  ethernets:\n")
	for i, n := range nics {
		fmt.Fprintf(&b, "    net%d:\n      match:\n        macaddress: \"%s\"\n      set-name: net%d\n", i, n.MAC, i)
		if len(n.IPs) == 0 {
			b.WriteString("      dhcp4: true\n")
			continue
		}
		b.WriteString("      dhcp4: false\n      addresses:\n")
		for _, c := range cidrs(n) {
			fmt.Fprintf(&b, "        - \"%s\"\n", c)
		}
		if n.Gateway != "" {
			fmt.Fprintf(&b, "      routes:\n        - to: default\n          via: \"%s\"\n", n.Gateway)
		}
		if len(n.DNS) > 0 {
			fmt.Fprintf(&b, "      nameservers:\n        addresses: [%s]\n", quoteJoin(n.DNS))
		}
	}
	return b.String()
}

// NMKeyfile renders a NetworkManager keyfile for one NIC.
func NMKeyfile(i int, n model.NIC) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Généré par MigrateV2P\n[connection]\nid=migratev2p-net%d\ntype=ethernet\nautoconnect=true\n\n[ethernet]\nmac-address=%s\n\n", i, strings.ToUpper(n.MAC))
	var v4, v6 []model.IPAddr
	for _, ip := range n.IPs {
		if strings.Contains(ip.Address, ":") {
			v6 = append(v6, ip)
		} else {
			v4 = append(v4, ip)
		}
	}
	if len(v4) == 0 {
		b.WriteString("[ipv4]\nmethod=auto\n")
	} else {
		b.WriteString("[ipv4]\nmethod=manual\n")
		for k, ip := range v4 {
			fmt.Fprintf(&b, "address%d=%s/%d\n", k+1, ip.Address, ip.Prefix)
		}
		if n.Gateway != "" {
			fmt.Fprintf(&b, "gateway=%s\n", n.Gateway)
		}
		if len(n.DNS) > 0 {
			fmt.Fprintf(&b, "dns=%s;\n", strings.Join(n.DNS, ";"))
		}
	}
	if len(v6) == 0 {
		b.WriteString("\n[ipv6]\nmethod=auto\n")
	} else {
		b.WriteString("\n[ipv6]\nmethod=manual\n")
		for k, ip := range v6 {
			fmt.Fprintf(&b, "address%d=%s/%d\n", k+1, ip.Address, ip.Prefix)
		}
	}
	return b.String()
}

// Ifupdown renders /etc/network/interfaces, using names pinned by LinkFile.
func Ifupdown(nics []model.NIC) string {
	var b strings.Builder
	b.WriteString("# Généré par MigrateV2P (ancienne config : interfaces.migratev2p.bak)\nauto lo\niface lo inet loopback\n")
	for i, n := range nics {
		fmt.Fprintf(&b, "\nauto net%d\n", i)
		if len(n.IPs) == 0 {
			fmt.Fprintf(&b, "iface net%d inet dhcp\n", i)
			continue
		}
		for k, c := range cidrs(n) {
			fam := "inet"
			if strings.Contains(c, ":") {
				fam = "inet6"
			}
			fmt.Fprintf(&b, "iface net%d %s static\n    address %s\n", i, fam, c)
			if k == 0 && n.Gateway != "" && fam == "inet" {
				fmt.Fprintf(&b, "    gateway %s\n", n.Gateway)
			}
			if k == 0 && len(n.DNS) > 0 {
				fmt.Fprintf(&b, "    dns-nameservers %s\n", strings.Join(n.DNS, " "))
			}
		}
	}
	return b.String()
}

// LinkFile pins a stable interface name (netN) on the preserved MAC (systemd-udevd).
func LinkFile(i int, n model.NIC) string {
	return fmt.Sprintf("# Généré par MigrateV2P\n[Match]\nMACAddress=%s\n\n[Link]\nName=net%d\n", n.MAC, i)
}

// LinuxScript returns the script run inside the copy (never inside the source VM).
func LinuxScript(nics []model.NIC) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n# MigrateV2P : configuration réseau de la copie Proxmox\nset -e\nBK=/root/migratev2p-backup\nmkdir -p \"$BK\"\n")
	b.WriteString("mkdir -p /etc/systemd/network\n")
	for i, n := range nics {
		fmt.Fprintf(&b, "cat > /etc/systemd/network/10-migratev2p-net%d.link <<'EOF'\n%sEOF\n", i, LinkFile(i, n))
	}
	b.WriteString("# cloud-init ne doit pas réécrire le réseau au premier démarrage\nif [ -d /etc/cloud/cloud.cfg.d ]; then echo 'network: {config: disabled}' > /etc/cloud/cloud.cfg.d/99-migratev2p.cfg; fi\n")
	b.WriteString("if [ -d /etc/netplan ] && ls /etc/netplan/*.yaml >/dev/null 2>&1 || command -v netplan >/dev/null 2>&1; then\n")
	b.WriteString("  mkdir -p /etc/netplan; for f in /etc/netplan/*.yaml; do [ -e \"$f\" ] && mv \"$f\" \"$BK/\"; done\n")
	fmt.Fprintf(&b, "  cat > /etc/netplan/01-migratev2p.yaml <<'EOF'\n%sEOF\n  chmod 600 /etc/netplan/01-migratev2p.yaml\n", Netplan(nics))
	b.WriteString("elif [ -d /etc/NetworkManager ]; then\n")
	b.WriteString("  mkdir -p /etc/NetworkManager/system-connections \"$BK/nm\" \"$BK/ifcfg\"\n")
	b.WriteString("  for f in /etc/NetworkManager/system-connections/*; do [ -e \"$f\" ] && grep -q 'type=ethernet' \"$f\" && mv \"$f\" \"$BK/nm/\"; done\n")
	b.WriteString("  for f in /etc/sysconfig/network-scripts/ifcfg-*; do [ -e \"$f\" ] && [ \"$(basename \"$f\")\" != ifcfg-lo ] && mv \"$f\" \"$BK/ifcfg/\"; done\n")
	for i, n := range nics {
		fmt.Fprintf(&b, "  cat > /etc/NetworkManager/system-connections/migratev2p-net%d.nmconnection <<'EOF'\n%sEOF\n  chmod 600 /etc/NetworkManager/system-connections/migratev2p-net%d.nmconnection\n", i, NMKeyfile(i, n), i)
	}
	b.WriteString("elif [ -f /etc/network/interfaces ]; then\n")
	b.WriteString("  cp /etc/network/interfaces \"$BK/interfaces.migratev2p.bak\"\n")
	fmt.Fprintf(&b, "  cat > /etc/network/interfaces <<'EOF'\n%sEOF\n", Ifupdown(nics))
	b.WriteString("else\n  echo 'MigrateV2P : pile réseau non reconnue' >&2\n  exit 3\nfi\n")
	return b.String()
}

// WindowsScript returns the PowerShell run at the copy's first boot.
func WindowsScript(nics []model.NIC) string {
	var b strings.Builder
	b.WriteString("# MigrateV2P : configuration réseau de la copie Proxmox\n$ErrorActionPreference = 'Continue'\nStart-Transcript -Path C:\\MigrateV2P\\netconfig.log -Append\n")
	b.WriteString("# Attendre que les cartes VirtIO soient prêtes\nfor ($i = 0; $i -lt 60; $i++) { if ((Get-NetAdapter -Physical | Where-Object Status -ne 'Disabled').Count -ge " + fmt.Sprint(len(nics)) + ") { break }; Start-Sleep 5 }\n")
	for _, n := range nics {
		mac := strings.ToUpper(strings.ReplaceAll(n.MAC, ":", "-"))
		fmt.Fprintf(&b, "\n$a = Get-NetAdapter -Physical | Where-Object MacAddress -eq '%s'\nif ($a) {\n", mac)
		if len(n.IPs) == 0 {
			b.WriteString("  Set-NetIPInterface -InterfaceIndex $a.ifIndex -Dhcp Enabled\n}\n")
			continue
		}
		b.WriteString("  Get-NetIPAddress -InterfaceIndex $a.ifIndex -ErrorAction SilentlyContinue | Where-Object PrefixOrigin -ne 'WellKnown' | Remove-NetIPAddress -Confirm:$false\n")
		b.WriteString("  Remove-NetRoute -InterfaceIndex $a.ifIndex -DestinationPrefix '0.0.0.0/0' -Confirm:$false -ErrorAction SilentlyContinue\n")
		for k, ip := range n.IPs {
			gw := ""
			if k == 0 && n.Gateway != "" && !strings.Contains(ip.Address, ":") {
				gw = fmt.Sprintf(" -DefaultGateway '%s'", n.Gateway)
			}
			fmt.Fprintf(&b, "  New-NetIPAddress -InterfaceIndex $a.ifIndex -IPAddress '%s' -PrefixLength %d%s\n", ip.Address, ip.Prefix, gw)
		}
		if len(n.DNS) > 0 {
			fmt.Fprintf(&b, "  Set-DnsClientServerAddress -InterfaceIndex $a.ifIndex -ServerAddresses %s\n", singleQuoteJoin(n.DNS))
		}
		fmt.Fprintf(&b, "} else { Write-Output 'Carte %s introuvable' }\n", mac)
	}
	b.WriteString("\n# Retirer les anciennes cartes VMware devenues fantômes (l'IP fixe y restait attachée)\nGet-PnpDevice -Class Net -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq 'Unknown' -and $_.FriendlyName -match 'vmxnet|Intel\\(R\\) 82574L|E1000' } | ForEach-Object { pnputil /remove-device $_.InstanceId }\nStop-Transcript\n")
	return b.String()
}

func quoteJoin(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = `"` + x + `"`
	}
	return strings.Join(q, ", ")
}

func singleQuoteJoin(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = "'" + x + "'"
	}
	return strings.Join(q, ",")
}
