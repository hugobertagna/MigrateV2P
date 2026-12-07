// Package vsphere is a minimal vSphere Automation REST client (vCenter 7.0U2+ "/api" endpoints).
//
// It only exposes read operations and power operations. By design it has no
// call that deletes or reconfigures anything on VMware.
package vsphere

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"migratev2p/internal/model"
)

// Client talks to one vCenter.
type Client struct {
	base     string
	user     string
	password string
	http     *http.Client

	mu      sync.Mutex
	session string
}

// New creates a client. insecure skips TLS verification (self-signed vCenter).
func New(baseURL, user, password string, insecure bool) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in for self-signed vCenter
	}
	return &Client{
		base:     strings.TrimRight(baseURL, "/"),
		user:     user,
		password: password,
		http:     &http.Client{Transport: tr, Timeout: 60 * time.Second},
	}
}

// Error is a non-2xx answer from vCenter.
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string { return fmt.Sprintf("vcenter: HTTP %d: %s", e.Status, e.Body) }

func (c *Client) login(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/session", nil)
	req.SetBasicAuth(c.user, c.password)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return &Error{resp.StatusCode, "login failed"}
	}
	var tok string
	if err := json.Unmarshal(b, &tok); err != nil {
		return fmt.Errorf("vcenter: bad session answer: %w", err)
	}
	c.session = tok
	return nil
}

// do sends a request, logging in (again) when needed, and decodes JSON into out.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if c.session == "" {
			if err := c.login(ctx); err != nil {
				return err
			}
		}
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequestWithContext(ctx, method, c.base+path, rd)
		req.Header.Set("vmware-api-session-id", c.session)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return err
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.session = ""
			continue
		}
		if resp.StatusCode/100 != 2 {
			return &Error{resp.StatusCode, truncate(string(b), 300)}
		}
		if out != nil && len(b) > 0 {
			return json.Unmarshal(b, out)
		}
		return nil
	}
	return &Error{http.StatusUnauthorized, "session expired"}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// Host is an ESXi host summary.
type Host struct {
	ID    string `json:"host"`
	Name  string `json:"name"`
	State string `json:"connection_state"`
}

// ListHosts lists ESXi hosts.
func (c *Client) ListHosts(ctx context.Context) ([]Host, error) {
	var hs []Host
	err := c.do(ctx, http.MethodGet, "/api/vcenter/host", nil, &hs)
	sort.Slice(hs, func(i, j int) bool { return hs[i].Name < hs[j].Name })
	return hs, err
}

type vmSummary struct {
	VM         string `json:"vm"`
	Name       string `json:"name"`
	PowerState string `json:"power_state"`
}

type vmDetail struct {
	Name    string              `json:"name"`
	GuestOS string              `json:"guest_OS"`
	Power   string              `json:"power_state"`
	CPU     struct{ Count int } `json:"cpu"`
	Memory  struct {
		SizeMiB int `json:"size_MiB"`
	} `json:"memory"`
	Boot struct {
		Type string `json:"type"`
	} `json:"boot"`
	Disks map[string]struct {
		Label    string `json:"label"`
		Capacity int64  `json:"capacity"`
		Backing  struct {
			VMDKFile string `json:"vmdk_file"`
		} `json:"backing"`
	} `json:"disks"`
	NICs map[string]struct {
		Label      string `json:"label"`
		MACAddress string `json:"mac_address"`
		Backing    struct {
			Network     string `json:"network"`
			NetworkName string `json:"network_name"`
		} `json:"backing"`
	} `json:"nics"`
}

type guestIface struct {
	MACAddress string `json:"mac_address"`
	NIC        string `json:"nic"`
	IP         struct {
		IPAddresses []struct {
			IPAddress    string `json:"ip_address"`
			PrefixLength int    `json:"prefix_length"`
			State        string `json:"state"`
		} `json:"ip_addresses"`
	} `json:"ip"`
	DNS struct {
		IPAddresses []string `json:"ip_addresses"`
	} `json:"dns"`
}

type guestRoute struct {
	Network        string `json:"network"`
	PrefixLength   int    `json:"prefix_length"`
	GatewayAddress string `json:"gateway_address"`
	InterfaceIndex *int   `json:"interface_index"`
}

type guestNetworking struct {
	DNS struct {
		Servers []string `json:"servers"`
	} `json:"dns"`
}

// ListVMs returns full details for every VM on the given host (moref id).
func (c *Client) ListVMs(ctx context.Context, host Host) ([]model.SourceVM, error) {
	var sums []vmSummary
	if err := c.do(ctx, http.MethodGet, "/api/vcenter/vm?hosts="+url.QueryEscape(host.ID), nil, &sums); err != nil {
		return nil, err
	}
	out := make([]model.SourceVM, 0, len(sums))
	for _, s := range sums {
		vm, err := c.GetVM(ctx, s.VM)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		vm.Host = host.Name
		out = append(out, vm)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

var snapshotDisk = regexp.MustCompile(`-\d{6}\.vmdk$`)

// GetVM reads one VM, including guest networking when VMware Tools runs.
func (c *Client) GetVM(ctx context.Context, id string) (model.SourceVM, error) {
	var d vmDetail
	if err := c.do(ctx, http.MethodGet, "/api/vcenter/vm/"+id, nil, &d); err != nil {
		return model.SourceVM{}, err
	}
	vm := model.SourceVM{
		ID: id, Name: d.Name, GuestOS: d.GuestOS, OSFamily: model.OSFamilyOf(d.GuestOS),
		PowerState: d.Power, CPU: d.CPU.Count, MemoryMB: d.Memory.SizeMiB,
		Firmware: strings.ToLower(d.Boot.Type),
	}
	for _, k := range sortedKeys(d.Disks) {
		dk := d.Disks[k]
		ds, _ := SplitDatastorePath(dk.Backing.VMDKFile)
		if snapshotDisk.MatchString(dk.Backing.VMDKFile) {
			vm.HasSnapshots = true
		}
		vm.Disks = append(vm.Disks, model.Disk{Label: dk.Label, SizeGB: int((dk.Capacity + (1<<30 - 1)) >> 30), Datastore: ds, Path: dk.Backing.VMDKFile})
	}
	for _, k := range sortedKeys(d.NICs) {
		n := d.NICs[k]
		vm.NICs = append(vm.NICs, model.NIC{Label: n.Label, MAC: strings.ToLower(n.MACAddress), PortGroup: n.Backing.NetworkName})
	}
	var tools struct {
		RunState string `json:"run_state"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/vcenter/vm/"+id+"/tools", nil, &tools); err == nil {
		vm.ToolsRunning = tools.RunState == "RUNNING"
	}
	if vm.ToolsRunning {
		_ = c.fillGuestNet(ctx, &vm) // best effort: missing data shows up as "IP à saisir"
	}
	return vm, nil
}

func (c *Client) fillGuestNet(ctx context.Context, vm *model.SourceVM) error {
	var ifs []guestIface
	if err := c.do(ctx, http.MethodGet, "/api/vcenter/vm/"+vm.ID+"/guest/networking/interfaces", nil, &ifs); err != nil {
		return err
	}
	var routes []guestRoute
	_ = c.do(ctx, http.MethodGet, "/api/vcenter/vm/"+vm.ID+"/guest/networking/routes", nil, &routes)
	var gn guestNetworking
	_ = c.do(ctx, http.MethodGet, "/api/vcenter/vm/"+vm.ID+"/guest/networking", nil, &gn)
	ApplyGuestNet(vm, ifs, routes, gn.DNS.Servers)
	return nil
}

// ApplyGuestNet merges guest networking data into the VM's NICs (matched by MAC).
func ApplyGuestNet(vm *model.SourceVM, ifs []guestIface, routes []guestRoute, dns []string) {
	for idx, gi := range ifs {
		mac := strings.ToLower(gi.MACAddress)
		for i := range vm.NICs {
			n := &vm.NICs[i]
			if n.MAC != mac {
				continue
			}
			for _, a := range gi.IP.IPAddresses {
				if a.State != "" && a.State != "PREFERRED" {
					continue
				}
				if strings.HasPrefix(strings.ToLower(a.IPAddress), "fe80:") {
					continue
				}
				n.IPs = append(n.IPs, model.IPAddr{Address: a.IPAddress, Prefix: a.PrefixLength})
			}
			n.DNS = gi.DNS.IPAddresses
			if len(n.DNS) == 0 {
				n.DNS = dns
			}
			for _, r := range routes {
				if r.InterfaceIndex != nil && *r.InterfaceIndex == idx && r.PrefixLength == 0 && r.GatewayAddress != "" && !strings.Contains(r.GatewayAddress, ":") {
					n.Gateway = r.GatewayAddress
				}
			}
		}
	}
}

// SplitDatastorePath splits "[ds1] dir/file.vmdk" into ("ds1", "dir/file.vmdk").
func SplitDatastorePath(p string) (string, string) {
	if strings.HasPrefix(p, "[") {
		if i := strings.Index(p, "]"); i > 0 {
			return p[1:i], strings.TrimSpace(p[i+1:])
		}
	}
	return "", p
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// PowerState returns POWERED_ON / POWERED_OFF / SUSPENDED.
func (c *Client) PowerState(ctx context.Context, id string) (string, error) {
	var p struct {
		State string `json:"state"`
	}
	err := c.do(ctx, http.MethodGet, "/api/vcenter/vm/"+id+"/power", nil, &p)
	return p.State, err
}

// GuestShutdown asks the guest OS to shut down through VMware Tools.
func (c *Client) GuestShutdown(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/vcenter/vm/"+id+"/guest/power?action=shutdown", nil, nil)
}

// PowerOff hard-stops the VM (only used when the user allowed forced shutdown).
func (c *Client) PowerOff(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/vcenter/vm/"+id+"/power?action=stop", nil, nil)
}

// PowerOn starts the VM.
func (c *Client) PowerOn(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/vcenter/vm/"+id+"/power?action=start", nil, nil)
}
