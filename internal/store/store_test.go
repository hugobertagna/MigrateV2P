package store

import (
	"path/filepath"
	"testing"

	"migratev2p/internal/model"
)

func TestPersistAndReload(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(func(st *State) error {
		st.Mappings.Networks["PG-Serveurs"] = model.NetTarget{Bridge: "vmbr0", VLAN: 20}
		st.Waves = append(st.Waves, model.Wave{ID: "w1", Mode: model.ModeTest})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	s2.View(func(st *State) {
		if st.Mappings.Networks["PG-Serveurs"].VLAN != 20 || len(st.Waves) != 1 {
			t.Fatalf("reload lost data: %+v", st)
		}
	})
}
