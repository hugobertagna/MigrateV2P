// Package model holds MigrateV2P's domain types.
package model

import (
	"encoding/json"
	"time"
)

// OS families.
const (
	OSLinux   = "linux"
	OSWindows = "windows"
	OSOther   = "other"
)

// Migration modes.
const (
	ModeTest    = "test"
	ModeCutover = "cutover"
)

// Statuses for waves, items and steps.
const (
	StatusPending = "pending"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// IPAddr is one address with its prefix length.
type IPAddr struct {
	Address string `json:"address"`
	Prefix  int    `json:"prefix"`
}

// NIC is a source network adapter and its guest IP configuration.
type NIC struct {
	Label     string   `json:"label"`      // e.g. "Network adapter 1"
	GuestName string   `json:"guest_name"` // e.g. ens192 / Ethernet0, when known
	MAC       string   `json:"mac"`
	PortGroup string   `json:"port_group"`
	VLAN      int      `json:"vlan"`
	IPs       []IPAddr `json:"ips"`
	Gateway   string   `json:"gateway"`
	DNS       []string `json:"dns"`
	Manual    bool     `json:"manual"` // IP config entered by the user
}

// Disk is a source virtual disk.
type Disk struct {
	Label     string `json:"label"`
	SizeGB    int    `json:"size_gb"`
	Datastore string `json:"datastore"`
	Path      string `json:"path"` // "[datastore] vm/vm.vmdk"
}

// SourceVM is a VM read from vSphere.
type SourceVM struct {
	ID           string   `json:"id"` // vSphere moref, e.g. vm-42
	Name         string   `json:"name"`
	Host         string   `json:"host"`
	Datacenter   string   `json:"datacenter"`
	Cluster      string   `json:"cluster,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	GuestOS      string   `json:"guest_os"`
	OSFamily     string   `json:"os_family"`
	PowerState   string   `json:"power_state"` // POWERED_ON / POWERED_OFF
	CPU          int      `json:"cpu"`
	MemoryMB     int      `json:"memory_mb"`
	Firmware     string   `json:"firmware"` // bios / efi
	Disks        []Disk   `json:"disks"`
	NICs         []NIC    `json:"nics"`
	ToolsRunning bool     `json:"tools_running"`
	HasSnapshots bool     `json:"has_snapshots"`
	VMXPath      string   `json:"vmx_path"`             // "[datastore] vm/vm.vmx", used by the import
	ReadError    string   `json:"read_error,omitempty"` // details could not be read from vCenter
}

// TotalDiskGB sums disk sizes.
func (v SourceVM) TotalDiskGB() int {
	n := 0
	for _, d := range v.Disks {
		n += d.SizeGB
	}
	return n
}

// NetTarget is where a port group lands on Proxmox.
type NetTarget struct {
	Bridge string `json:"bridge"`
	VLAN   int    `json:"vlan"` // 0 = untagged
}

// Mappings link vSphere objects to Proxmox objects.
type Mappings struct {
	Networks   map[string]NetTarget `json:"networks"`   // port group -> bridge/tag
	Hosts      map[string]string    `json:"hosts"`      // ESXi host -> default PVE node
	Datastores map[string]string    `json:"datastores"` // datastore -> PVE storage
}

// LogLine is one timestamped log entry.
type LogLine struct {
	At    time.Time `json:"at"`
	Level string    `json:"level"` // info / warn / error
	Msg   string    `json:"msg"`
}

// Step is one stage of an item's migration.
type Step struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Status   string `json:"status"`
	Progress int    `json:"progress"` // 0..100
	Detail   string `json:"detail,omitempty"`
}

// WaveItem is one VM inside a wave.
type WaveItem struct {
	VM         SourceVM  `json:"vm"`
	TargetNode string    `json:"target_node"`
	Storage    string    `json:"storage"`
	VMID       int       `json:"vmid"`
	Status     string    `json:"status"`
	Steps      []Step    `json:"steps"`
	Logs       []LogLine `json:"logs"`
	Error      string    `json:"error,omitempty"`
}

// Wave is a batch of VMs migrated together.
type Wave struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Mode        string     `json:"mode"`
	Status      string     `json:"status"`
	Parallelism int        `json:"parallelism"`
	ForceOff    bool       `json:"force_off"` // allow a hard power-off if the guest shutdown fails
	Created     time.Time  `json:"created"`
	Started     *time.Time `json:"started,omitempty"`
	Finished    *time.Time `json:"finished,omitempty"`
	Items       []WaveItem `json:"items"`
}

// Clone returns a deep copy of the wave (safe to read outside the store lock).
func (w Wave) Clone() Wave {
	b, _ := json.Marshal(w)
	var c Wave
	_ = json.Unmarshal(b, &c)
	return c
}
