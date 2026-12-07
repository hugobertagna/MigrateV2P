// Package proxmox is a minimal Proxmox VE API client (token auth).
package proxmox

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Client talks to one Proxmox VE cluster.
type Client struct {
	base  string
	token string // "user@realm!id=secret"
	http  *http.Client
	// PollEvery is the task polling interval.
	PollEvery time.Duration
}

// New creates a client for e.g. https://pve3:8006.
func New(baseURL, tokenID, secret string, insecure bool) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in for self-signed PVE
	}
	return &Client{
		base:      strings.TrimRight(baseURL, "/") + "/api2/json",
		token:     tokenID + "=" + secret,
		http:      &http.Client{Transport: tr, Timeout: 120 * time.Second},
		PollEvery: 2 * time.Second,
	}
}

// Error is a non-2xx answer from Proxmox.
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string { return fmt.Sprintf("proxmox: HTTP %d: %s", e.Status, e.Body) }

func (c *Client) do(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	full := c.base + path
	if form != nil && method == http.MethodGet {
		full += "?" + form.Encode()
	} else if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, full, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		msg := string(b)
		if resp.Status != "" && len(msg) == 0 {
			msg = resp.Status
		}
		if len(msg) > 400 {
			msg = msg[:400] + "…"
		}
		return &Error{resp.StatusCode, msg}
	}
	if out == nil {
		return nil
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return err
	}
	return json.Unmarshal(env.Data, out)
}

// Node is a cluster node.
type Node struct {
	Name   string `json:"node"`
	Status string `json:"status"`
}

// Nodes lists cluster nodes.
func (c *Client) Nodes(ctx context.Context) ([]Node, error) {
	var ns []Node
	err := c.do(ctx, http.MethodGet, "/nodes", nil, &ns)
	sort.Slice(ns, func(i, j int) bool { return ns[i].Name < ns[j].Name })
	return ns, err
}

// Bridges lists Linux/OVS bridges of a node.
func (c *Client) Bridges(ctx context.Context, node string) ([]string, error) {
	var ifs []struct {
		Iface string `json:"iface"`
	}
	if err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/network", url.Values{"type": {"any_bridge"}}, &ifs); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ifs))
	for _, i := range ifs {
		out = append(out, i.Iface)
	}
	sort.Strings(out)
	return out, nil
}

// Storage is a node storage.
type Storage struct {
	Name    string `json:"storage"`
	Type    string `json:"type"`
	Content string `json:"content"`
	Avail   int64  `json:"avail"`
	Active  int    `json:"active"`
}

// Storages lists storages of a node.
func (c *Client) Storages(ctx context.Context, node string) ([]Storage, error) {
	var ss []Storage
	err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/storage", nil, &ss)
	sort.Slice(ss, func(i, j int) bool { return ss[i].Name < ss[j].Name })
	return ss, err
}

// DiskStorages keeps the storages able to hold VM disks.
func DiskStorages(ss []Storage) []Storage {
	var out []Storage
	for _, s := range ss {
		if strings.Contains(s.Content, "images") {
			out = append(out, s)
		}
	}
	return out
}

// ExistingVMIDs returns every VMID (VMs and containers) in the cluster.
func (c *Client) ExistingVMIDs(ctx context.Context) (map[int]bool, error) {
	var rs []struct {
		VMID int `json:"vmid"`
	}
	if err := c.do(ctx, http.MethodGet, "/cluster/resources", url.Values{"type": {"vm"}}, &rs); err != nil {
		return nil, err
	}
	m := make(map[int]bool, len(rs))
	for _, r := range rs {
		m[r.VMID] = true
	}
	return m, nil
}

// NextID asks the cluster for the next free VMID.
func (c *Client) NextID(ctx context.Context) (int, error) {
	var s json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/cluster/nextid", nil, &s); err != nil {
		return 0, err
	}
	str := strings.Trim(string(s), `"`)
	return strconv.Atoi(str)
}

// AllocateVMIDs returns n free VMIDs starting from the cluster's next id,
// skipping any already used or already handed out.
func AllocateVMIDs(start int, n int, taken map[int]bool) []int {
	var out []int
	for id := start; len(out) < n; id++ {
		if !taken[id] {
			out = append(out, id)
		}
	}
	return out
}

// EnsureESXiStorage creates (if missing) an "esxi" import storage pointing at an ESXi host.
// It reports whether it created the storage, so the caller can remove only what it added.
func (c *Client) EnsureESXiStorage(ctx context.Context, name, server, user, password string, skipCert bool) (created bool, err error) {
	var ss []struct {
		Storage string `json:"storage"`
	}
	if err := c.do(ctx, http.MethodGet, "/storage", nil, &ss); err != nil {
		return false, err
	}
	for _, s := range ss {
		if s.Storage == name {
			return false, nil
		}
	}
	f := url.Values{"storage": {name}, "type": {"esxi"}, "server": {server}, "username": {user}, "password": {password}, "content": {"import"}}
	if skipCert {
		f.Set("skip-cert-verification", "1")
	}
	return true, c.do(ctx, http.MethodPost, "/storage", f, nil)
}

// RemoveStorage removes a storage definition on Proxmox (only ones MigrateV2P created).
func (c *Client) RemoveStorage(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/storage/"+url.PathEscape(name), nil, nil)
}

// ImportVolumes lists the importable guests (.vmx volumes) on an esxi storage.
func (c *Client) ImportVolumes(ctx context.Context, node, storage string) ([]string, error) {
	var vs []struct {
		VolID string `json:"volid"`
	}
	if err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/storage/"+storage+"/content", url.Values{"content": {"import"}}, &vs); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.VolID)
	}
	return out, nil
}

// FindVMXVolume picks the .vmx volume of a VM given its datastore and folder.
func FindVMXVolume(vols []string, datastore, folder string) (string, bool) {
	needle := "/" + datastore + "/" + folder + "/"
	for _, v := range vols {
		if strings.HasSuffix(v, ".vmx") && strings.Contains(v, needle) {
			return v, true
		}
	}
	return "", false
}

// ImportMetadata is what Proxmox proposes for importing one guest.
type ImportMetadata struct {
	CreateArgs map[string]any            `json:"create-args"`
	Disks      map[string]ImportDisk     `json:"disks"`
	Net        map[string]map[string]any `json:"net"`
	Warnings   []map[string]any          `json:"warnings"`
}

// ImportDisk is a source disk in the import metadata.
type ImportDisk struct {
	VolID string `json:"volid"`
	Size  int64  `json:"size"`
}

// GetImportMetadata reads the import proposal for a .vmx volume.
func (c *Client) GetImportMetadata(ctx context.Context, node, storage, volid string) (ImportMetadata, error) {
	var m ImportMetadata
	err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/storage/"+storage+"/import-metadata", url.Values{"volume": {volid}}, &m)
	return m, err
}

// CreateVM creates a VM (params are qm create options) and returns the task UPID.
func (c *Client) CreateVM(ctx context.Context, node string, params url.Values) (string, error) {
	var upid string
	err := c.do(ctx, http.MethodPost, "/nodes/"+node+"/qemu", params, &upid)
	return upid, err
}

// SetConfig updates a VM's config synchronously.
func (c *Client) SetConfig(ctx context.Context, node string, vmid int, params url.Values) error {
	return c.do(ctx, http.MethodPut, "/nodes/"+node+"/qemu/"+strconv.Itoa(vmid)+"/config", params, nil)
}

// GetConfig reads a VM's current config.
func (c *Client) GetConfig(ctx context.Context, node string, vmid int) (map[string]any, error) {
	var m map[string]any
	err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/qemu/"+strconv.Itoa(vmid)+"/config", nil, &m)
	return m, err
}

// DiskVolumes extracts disk volume ids (not CD-ROMs) from a VM config, sorted by key.
func DiskVolumes(cfg map[string]any) []string {
	var keys []string
	for k := range cfg {
		for _, p := range []string{"scsi", "sata", "virtio", "ide", "efidisk", "tpmstate"} {
			if strings.HasPrefix(k, p) && k != "scsihw" {
				if _, err := strconv.Atoi(strings.TrimPrefix(k, p)); err == nil {
					keys = append(keys, k)
				}
			}
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		v, _ := cfg[k].(string)
		if v == "" || strings.Contains(v, "media=cdrom") || strings.HasPrefix(k, "efidisk") || strings.HasPrefix(k, "tpmstate") {
			continue
		}
		out = append(out, strings.SplitN(v, ",", 2)[0])
	}
	return out
}

// Start starts a VM and returns the task UPID.
func (c *Client) Start(ctx context.Context, node string, vmid int) (string, error) {
	var upid string
	err := c.do(ctx, http.MethodPost, "/nodes/"+node+"/qemu/"+strconv.Itoa(vmid)+"/status/start", url.Values{}, &upid)
	return upid, err
}

// TaskStatus is a task's state.
type TaskStatus struct {
	Status     string `json:"status"` // running / stopped
	ExitStatus string `json:"exitstatus"`
}

// TaskLogTail returns the last lines of a task log (used for progress).
func (c *Client) TaskLogTail(ctx context.Context, node, upid string, n int) ([]string, error) {
	var ls []struct {
		T string `json:"t"`
	}
	if err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/tasks/"+url.PathEscape(upid)+"/log", url.Values{"limit": {"5000"}}, &ls); err != nil {
		return nil, err
	}
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.T
	}
	return out, nil
}

// WaitTask polls a task until it stops. onTick (optional) receives the last log line.
func (c *Client) WaitTask(ctx context.Context, node, upid string, onTick func(last string)) error {
	for {
		var st TaskStatus
		if err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/tasks/"+url.PathEscape(upid)+"/status", nil, &st); err != nil {
			return err
		}
		if onTick != nil {
			if ls, err := c.TaskLogTail(ctx, node, upid, 1); err == nil && len(ls) > 0 {
				onTick(ls[0])
			}
		}
		if st.Status == "stopped" {
			if st.ExitStatus != "OK" && !strings.HasPrefix(st.ExitStatus, "WARNINGS") {
				return fmt.Errorf("tâche Proxmox en échec : %s", st.ExitStatus)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.PollEvery):
		}
	}
}
