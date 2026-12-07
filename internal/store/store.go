// Package store persists MigrateV2P state as a JSON file.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"migratev2p/internal/model"
)

// State is everything MigrateV2P persists.
type State struct {
	Waves    []model.Wave           `json:"waves"`
	Mappings model.Mappings         `json:"mappings"`
	ManualIP map[string][]model.NIC `json:"manual_ip"` // VM id -> NICs entered by hand
}

// Store is a thread-safe JSON-backed state holder.
type Store struct {
	mu   sync.Mutex
	path string
	st   State
}

// Open loads the state file (or starts empty).
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.st); err != nil {
			return nil, err
		}
	}
	s.normalize()
	return s, nil
}

func (s *Store) normalize() {
	m := &s.st.Mappings
	if m.Networks == nil {
		m.Networks = map[string]model.NetTarget{}
	}
	if m.Hosts == nil {
		m.Hosts = map[string]string{}
	}
	if m.Datastores == nil {
		m.Datastores = map[string]string{}
	}
	if s.st.ManualIP == nil {
		s.st.ManualIP = map[string][]model.NIC{}
	}
}

// View runs fn with read access to the state.
func (s *Store) View(fn func(st *State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.st)
}

// Update runs fn with write access and persists the result atomically.
func (s *Store) Update(fn func(st *State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&s.st); err != nil {
		return err
	}
	s.normalize()
	return s.flush()
}

func (s *Store) flush() error {
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
