package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/patient-recall-follow-up-scheduler/internal/recall"
)

// Store keeps the recall register in memory and on disk in one plain JSON
// file. Writes go to a temporary file in the same directory, which is then
// renamed over the old one, so a crash or a full disk leaves the previous good
// file intact rather than half of a new one.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *recall.Register
}

// OpenStore loads the data file, or starts an empty register if there is none
// yet. It refuses an empty or unreadable file: opening it as a new register
// would hide the loss of every patient on it.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: recall.New()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new register", absolute)
	}
	loaded := &recall.Register{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is damaged or cut off (%v): put your backup copy in its place; nothing has been changed", absolute, err)
	}
	if loaded.Version == 0 {
		return nil, fmt.Errorf("the data file %s is not a recall register written by this tool: put your backup copy in its place", absolute)
	}
	loaded.Normalise()
	s.register = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown on screen.
func (s *Store) Path() string { return s.path }

// Read runs fn against the register under a read lock.
func (s *Store) Read(fn func(r *recall.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against a copy of the register, saves the copy, and only then
// makes it the register. If fn or the save fails, memory and disk both still
// hold what they held before.
func (s *Store) Write(fn func(r *recall.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.register)
	if err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	next := &recall.Register{}
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	next.Normalise()
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.register = next
	return nil
}

func (s *Store) save(register *recall.Register) error {
	raw, err := json.MarshalIndent(register, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// Patient names, phones and recall reasons are health data: readable by
	// the account that runs the tool and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
