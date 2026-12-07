package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadRoundTripAndPerms(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	c := Default()
	c.VCenter.Password = "secret"
	c.ESXiHosts["esxi-01"] = Cred{User: "root", Password: "pw"}
	if err := c.Save(p); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %v, want 0600", st.Mode().Perm())
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.VCenter.Password != "secret" || got.ESXiHosts["esxi-01"].Password != "pw" {
		t.Fatalf("round trip lost data: %+v", got)
	}
}

func TestRedactedHidesSecrets(t *testing.T) {
	c := Default()
	c.VCenter.Password = "a"
	c.Proxmox.Secret = "b"
	c.ESXiHosts["h"] = Cred{User: "root", Password: "c"}
	r := c.Redacted()
	if r.VCenter.Password == "a" || r.Proxmox.Secret == "b" || r.ESXiHosts["h"].Password == "c" {
		t.Fatal("secret leaked")
	}
	if c.ESXiHosts["h"].Password != "c" {
		t.Fatal("redaction mutated original")
	}
}

func TestLoadMissingGivesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || c.Listen == "" {
		t.Fatalf("got %v %v", c, err)
	}
}

func TestPasswordHash(t *testing.T) {
	h := HashPassword("correct horse")
	if !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong") || CheckPassword("garbage", "x") {
		t.Fatal("password check broken")
	}
}
