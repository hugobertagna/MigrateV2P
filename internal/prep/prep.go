// Package prep adapts the copied disks offline on the Proxmox node (over SSH):
// VirtIO drivers for Windows and the network configuration that keeps the IPs.
// It only ever touches the copy on Proxmox, never the source VM.
package prep

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"migratev2p/internal/guestnet"
	"migratev2p/internal/model"
)

// Runner executes a shell command on a node, feeding stdin.
type Runner interface {
	Run(ctx context.Context, host, cmd, stdin string) (string, error)
}

// SSHRunner uses the system ssh client (key-based auth, BatchMode).
type SSHRunner struct{ User string }

// Run implements Runner.
func (r SSHRunner) Run(ctx context.Context, host, cmd, stdin string) (string, error) {
	c := exec.CommandContext(ctx, "ssh", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new", r.User+"@"+host, cmd)
	c.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	err := c.Run()
	if err != nil {
		return out.String(), fmt.Errorf("%s : %w : %s", host, err, strings.TrimSpace(tail(out.String(), 400)))
	}
	return out.String(), nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// Preparer implements engine.Preparer.
type Preparer struct {
	R       Runner
	HostFor func(node string) string
}

var safeVol = regexp.MustCompile(`^[A-Za-z0-9._:/-]+$`)

// Commands returns the shell commands that prepare a copy (exported for tests and dry runs).
func Commands(it model.WaveItem, paths []string) (cmds []string, files map[string]string, err error) {
	files = map[string]string{}
	for _, p := range paths {
		if !safeVol.MatchString(p) {
			return nil, nil, fmt.Errorf("chemin de disque inattendu %q", p)
		}
	}
	adds := ""
	for _, p := range paths {
		adds += " -a " + p
	}
	id := strconv.Itoa(it.VMID)
	keepNet := !model.NICsHaveIP(it.VM.NICs) // IPs unknown: leave the guest network as it was
	switch it.VM.OSFamily {
	case model.OSLinux:
		if keepNet {
			return nil, files, nil
		}
		script := "/tmp/migratev2p-" + id + ".sh"
		files[script] = guestnet.LinuxScript(it.VM.NICs)
		cmds = append(cmds,
			"virt-customize"+adds+" --run "+script,
			"rm -f "+script, // our own temp file on the node
		)
	case model.OSWindows:
		virtio := "VIRTIO_WIN=${VIRTIO_WIN:-/var/lib/vz/template/iso/virtio-win.iso} virt-v2v-in-place -i disk " + paths[0]
		if keepNet {
			return []string{virtio}, files, nil
		}
		ps1 := "/tmp/migratev2p-" + id + ".ps1"
		files[ps1] = guestnet.WindowsScript(it.VM.NICs)
		cmds = append(cmds,
			virtio,
			"virt-customize"+adds+" --mkdir /MigrateV2P --upload "+ps1+":/MigrateV2P/netconfig.ps1"+
				` --firstboot-command 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\MigrateV2P\netconfig.ps1'`,
			"rm -f "+ps1,
		)
	default:
		return nil, files, nil
	}
	return cmds, files, nil
}

// Prepare implements engine.Preparer.
func (p Preparer) Prepare(ctx context.Context, it model.WaveItem, disks []string, log func(string)) error {
	if it.VM.OSFamily == model.OSOther {
		log("OS non reconnu : préparation ignorée, réseau à vérifier à la main")
		return nil
	}
	if !model.NICsHaveIP(it.VM.NICs) {
		if it.VM.OSFamily == model.OSLinux {
			log("IP inconnues : configuration réseau de la copie laissée telle quelle (à vérifier après démarrage)")
			return nil
		}
		log("IP inconnues : seuls les pilotes VirtIO sont injectés, réseau laissé tel quel")
	}
	host := p.HostFor(it.TargetNode)
	need := "virt-customize"
	if it.VM.OSFamily == model.OSWindows {
		need = "virt-v2v-in-place"
	}
	if _, err := p.R.Run(ctx, host, "command -v "+need, ""); err != nil {
		return fmt.Errorf("%s absent sur %s : installez libguestfs-tools (et virt-v2v pour Windows)", need, it.TargetNode)
	}
	var paths []string
	for _, d := range disks {
		if !safeVol.MatchString(d) {
			return fmt.Errorf("volume inattendu %q", d)
		}
		out, err := p.R.Run(ctx, host, "pvesm path "+d, "")
		if err != nil {
			return err
		}
		paths = append(paths, strings.TrimSpace(out))
	}
	cmds, files, err := Commands(it, paths)
	if err != nil {
		return err
	}
	for path, content := range files {
		if _, err := p.R.Run(ctx, host, "umask 077 && cat > "+path, content); err != nil {
			return err
		}
	}
	for _, c := range cmds {
		log("Nœud " + it.TargetNode + " : " + strings.SplitN(c, " ", 2)[0])
		if _, err := p.R.Run(ctx, host, c, ""); err != nil {
			return err
		}
	}
	if model.NICsHaveIP(it.VM.NICs) {
		log("Configuration réseau écrite dans la copie (MAC conservées)")
	}
	return nil
}
