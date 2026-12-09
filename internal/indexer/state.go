package indexer

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

// State remembers what was last sent to Hindsight, keyed by vault-relative path.
type State struct {
	Docs map[string]Entry `json:"docs"`
}

type Entry struct {
	Hash string    `json:"hash"`
	Kind note.Kind `json:"kind"`
}

func LoadState(path string) (*State, error) {
	s := &State{Docs: map[string]Entry{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read index state %s: %w", path, err)
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("index state %s is corrupt; delete it to re-index everything: %w", path, err)
	}
	if s.Docs == nil {
		s.Docs = map[string]Entry{}
	}
	return s, nil
}

// Save writes via a temp file in the same directory and renames it over path.
func (s *State) Save(path string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
