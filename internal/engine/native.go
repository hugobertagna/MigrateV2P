package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"migratev2p/internal/config"
	"migratev2p/internal/model"
	"migratev2p/internal/proxmox"
	"migratev2p/internal/vsphere"
)

// PVETarget adapts the Proxmox client to the Target interface.
type PVETarget struct{ C *proxmox.Client }

// ExistingVMIDs implements Target.
func (t PVETarget) ExistingVMIDs(ctx context.Context) (map[int]bool, error) {
	return t.C.ExistingVMIDs(ctx)
}

// NextID implements Target.
func (t PVETarget) NextID(ctx context.Context) (int, error) { return t.C.NextID(ctx) }

// StartVM implements Target.
func (t PVETarget) StartVM(ctx context.Context, node string, vmid int) error {
	upid, err := t.C.Start(ctx, node, vmid)
	if err != nil {
		return err
	}
	return t.C.WaitTask(ctx, node, upid, nil)
}

// NativeImport copies VMs with Proxmox's built-in ESXi importer, connected
// directly to the source ESXi host (much faster than going through vCenter).
type NativeImport struct {
	C    *proxmox.Client
	Cfg  *config.Config
	Maps func() model.Mappings
}

// StorageNameFor returns the import storage name used for an ESXi host.
func StorageNameFor(host string) string {
	s := strings.ToLower(host)
	s = regexp.MustCompile(`[^a-z0-9-]+`).ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 30 {
		s = s[:30]
	}
	return "mv2p-" + s
}

var pctRe = regexp.MustCompile(`\(([\d.]+)%\)`)

// ParseProgress extracts a percentage from a qemu-img/import log line.
func ParseProgress(line string) (int, bool) {
	m := pctRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	return int(f), true
}

// NetParam builds a Proxmox "netN" value for a NIC.
func NetParam(n model.NIC, t model.NetTarget, linkDown bool) string {
	v := fmt.Sprintf("virtio=%s,bridge=%s", strings.ToUpper(n.MAC), t.Bridge)
	if t.VLAN > 0 {
		v += fmt.Sprintf(",tag=%d", t.VLAN)
	}
	if linkDown {
		v += ",link_down=1"
	}
	return v
}

// BuildCreateParams turns the import proposal into qm create parameters,
// applying MigrateV2P's mappings (bridges, VLANs, MACs, link state, storage).
func BuildCreateParams(meta proxmox.ImportMetadata, w model.Wave, it model.WaveItem, maps model.Mappings) (url.Values, error) {
	p := url.Values{}
	for k, v := range meta.CreateArgs {
		if strings.HasPrefix(k, "net") || isDiskKey(k) {
			continue // NICs and disks are rebuilt from the mappings below
		}
		p.Set(k, fmt.Sprint(v))
	}
	p.Set("vmid", strconv.Itoa(it.VMID))
	p.Set("name", sanitizeName(it.VM.Name))
	p.Set("agent", "1")
	if it.VM.OSFamily == model.OSWindows || p.Get("scsihw") == "" {
		p.Set("scsihw", "virtio-scsi-single")
	}
	if len(meta.Disks) == 0 {
		return nil, errors.New("aucun disque proposé par l'import Proxmox")
	}
	keys := make([]string, 0, len(meta.Disks))
	for k := range meta.Disks {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		d := meta.Disks[k]
		storage := it.Storage
		if storage == "" {
			return nil, fmt.Errorf("aucun stockage cible pour le disque %s", k)
		}
		p.Set(k, fmt.Sprintf("%s:0,import-from=%s", storage, d.VolID))
	}
	if efi := p.Get("efidisk0"); efi != "" || strings.EqualFold(it.VM.Firmware, "efi") {
		p.Set("bios", "ovmf")
		p.Set("efidisk0", it.Storage+":1,efitype=4m,pre-enrolled-keys=0")
	}
	for i, n := range it.VM.NICs {
		t, ok := maps.Networks[n.PortGroup]
		if !ok || t.Bridge == "" {
			return nil, fmt.Errorf("port group %q sans correspondance réseau", n.PortGroup)
		}
		p.Set(fmt.Sprintf("net%d", i), NetParam(n, t, w.Mode == model.ModeTest))
	}
	return p, nil
}

var diskKey = regexp.MustCompile(`^(ide|sata|scsi|virtio|efidisk|tpmstate)\d+$`)

func isDiskKey(k string) bool { return diskKey.MatchString(k) }

var badName = regexp.MustCompile(`[^A-Za-z0-9.-]+`)

func sanitizeName(s string) string {
	s = strings.Trim(badName.ReplaceAllString(s, "-"), "-.")
	if s == "" {
		return "vm"
	}
	return s
}

// Copy implements Transfer.
func (n NativeImport) Copy(ctx context.Context, w model.Wave, it model.WaveItem, progress func(int, string)) ([]string, error) {
	cred, ok := n.Cfg.ESXiHosts[it.VM.Host]
	if !ok {
		return nil, fmt.Errorf("pas d'identifiants root pour l'hôte ESXi %s (Paramètres)", it.VM.Host)
	}
	storage := StorageNameFor(it.VM.Host)
	if _, err := n.C.EnsureESXiStorage(ctx, storage, it.VM.Host, cred.User, cred.Password, true); err != nil {
		return nil, fmt.Errorf("stockage d'import : %w", err)
	}
	if len(it.VM.Disks) == 0 {
		return nil, errors.New("VM sans disque")
	}
	ds, rel := vsphere.SplitDatastorePath(it.VM.Disks[0].Path)
	vols, err := n.C.ImportVolumes(ctx, it.TargetNode, storage)
	if err != nil {
		return nil, err
	}
	volid, ok := proxmox.FindVMXVolume(vols, ds, path.Dir(rel))
	if !ok {
		return nil, fmt.Errorf("fichier .vmx de %s introuvable sur %s", it.VM.Name, storage)
	}
	meta, err := n.C.GetImportMetadata(ctx, it.TargetNode, storage, volid)
	if err != nil {
		return nil, err
	}
	params, err := BuildCreateParams(meta, w, it, n.Maps())
	if err != nil {
		return nil, err
	}
	upid, err := n.C.CreateVM(ctx, it.TargetNode, params)
	if err != nil {
		return nil, err
	}
	if err := n.C.WaitTask(ctx, it.TargetNode, upid, func(last string) {
		if pct, ok := ParseProgress(last); ok {
			progress(pct, last)
		}
	}); err != nil {
		return nil, err
	}
	cfg, err := n.C.GetConfig(ctx, it.TargetNode, it.VMID)
	if err != nil {
		return nil, err
	}
	return proxmox.DiskVolumes(cfg), nil
}
