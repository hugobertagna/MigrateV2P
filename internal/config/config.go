// Package config loads and saves MigrateV2P settings.
package config

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Cred is a user/password pair.
type Cred struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

// VCenter holds the vCenter connection settings.
type VCenter struct {
	URL      string `json:"url"`
	User     string `json:"user"`
	Password string `json:"password"`
	Insecure bool   `json:"insecure"`
}

// Proxmox holds the Proxmox VE connection settings.
type Proxmox struct {
	URL      string `json:"url"`      // e.g. https://pve3:8006
	TokenID  string `json:"token_id"` // e.g. root@pam!migratev2p
	Secret   string `json:"secret"`
	Insecure bool   `json:"insecure"`
	SSHUser  string `json:"ssh_user"` // used for offline preparation on the node
	// SSHHosts maps a node name to the address used for SSH (defaults to the node name).
	SSHHosts map[string]string `json:"ssh_hosts,omitempty"`
}

// Config is the whole configuration file.
type Config struct {
	Listen    string          `json:"listen"`
	DataDir   string          `json:"data_dir"`
	VCenter   VCenter         `json:"vcenter"`
	ESXiHosts map[string]Cred `json:"esxi_hosts"` // ESXi host name -> root credentials (direct copy)
	Proxmox   Proxmox         `json:"proxmox"`
	Demo      bool            `json:"demo"`
	UI        UI              `json:"ui"`
}

// UI holds web interface access settings.
type UI struct {
	User         string `json:"user"`
	PasswordHash string `json:"password_hash"` // "sha256:<salt hex>:<hash hex>", see HashPassword
	TLSCert      string `json:"tls_cert"`
	TLSKey       string `json:"tls_key"`
}

// Default returns a config with sensible defaults.
func Default() *Config {
	return &Config{
		Listen:    "127.0.0.1:8080",
		DataDir:   "./data",
		ESXiHosts: map[string]Cred{},
		Proxmox:   Proxmox{SSHUser: "root", SSHHosts: map[string]string{}},
	}
}

// Load reads the config file. A missing file yields defaults.
func Load(path string) (*Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if c.ESXiHosts == nil {
		c.ESXiHosts = map[string]Cred{}
	}
	if c.Proxmox.SSHHosts == nil {
		c.Proxmox.SSHHosts = map[string]string{}
	}
	return c, nil
}

// Save writes the config with owner-only permissions (it contains secrets).
func (c *Config) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Redacted returns a copy safe to expose to the UI (no secrets).
func (c *Config) Redacted() Config {
	r := *c
	if r.VCenter.Password != "" {
		r.VCenter.Password = "********"
	}
	if r.Proxmox.Secret != "" {
		r.Proxmox.Secret = "********"
	}
	hosts := map[string]Cred{}
	for k, v := range c.ESXiHosts {
		if v.Password != "" {
			v.Password = "********"
		}
		hosts[k] = v
	}
	r.ESXiHosts = hosts
	return r
}

// HashPassword returns a salted, iterated SHA-256 hash for the UI password.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	return "sha256:" + hex.EncodeToString(salt) + ":" + hex.EncodeToString(derive(salt, pw))
}

// CheckPassword verifies a password against HashPassword's output.
func CheckPassword(hash, pw string) bool {
	parts := strings.Split(hash, ":")
	if len(parts) != 3 || parts[0] != "sha256" {
		return false
	}
	salt, err1 := hex.DecodeString(parts[1])
	want, err2 := hex.DecodeString(parts[2])
	if err1 != nil || err2 != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derive(salt, pw), want) == 1
}

func derive(salt []byte, pw string) []byte {
	h := sha256.Sum256(append(append([]byte{}, salt...), pw...))
	for i := 0; i < 100000; i++ {
		h = sha256.Sum256(append(h[:], salt...))
	}
	return h[:]
}
