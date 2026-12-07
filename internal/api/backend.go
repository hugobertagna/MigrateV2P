package api

import (
	"context"

	"migratev2p/internal/engine"
	"migratev2p/internal/model"
	"migratev2p/internal/proxmox"
)

// HostInventory is one ESXi host and its VMs.
type HostInventory struct {
	Name       string           `json:"name"`
	Datacenter string           `json:"datacenter,omitempty"`
	Cluster    string           `json:"cluster,omitempty"`
	VMs        []model.SourceVM `json:"vms"`
	Error      string           `json:"error,omitempty"`
}

// NodeInfo is one Proxmox node with what the mappings can target.
type NodeInfo struct {
	Name     string            `json:"name"`
	Online   bool              `json:"online"`
	Bridges  []string          `json:"bridges"`
	Storages []proxmox.Storage `json:"storages"`
}

// TargetInfo describes the Proxmox side.
type TargetInfo struct {
	Nodes  []NodeInfo `json:"nodes"`
	Taken  []int      `json:"taken_vmids"`
	NextID int        `json:"next_id"`
}

// ConnStatus is the result of a connection check.
type ConnStatus struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// Backend is the infrastructure MigrateV2P drives (real or demo).
type Backend interface {
	Name() string // "vcenter.local", "Démo"
	Inventory(ctx context.Context) ([]HostInventory, error)
	Target(ctx context.Context) (TargetInfo, error)
	Check(ctx context.Context) map[string]ConnStatus
	Engine() *engine.Engine
}
