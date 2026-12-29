package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/aerb-elora-radiation-safety-tld/internal/rad"
)

// Store keeps the register in memory and on disk in one JSON file, plus a
// vault folder beside it holding the filed documents, each named by its
// SHA-256.
//
// Writes go to a temporary file in the same folder and are renamed over the
// old one, so a crash leaves the previous good file. Memory changes only after
// the file is saved. The file holds workers' names and doses: it is created
// readable by its owner only (0600), and so are the vault files.
type Store struct {
	mu       sync.RWMutex
	path     string
	vault    string
	register *rad.Register
}

// OpenStore loads the data file, or starts an empty register if there is none
// yet. An empty, cut-off, unreadable or foreign file is refused with what to
// do, never opened as an empty register (the next save would overwrite it).
func OpenStore(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: abs, vault: strings.TrimSuffix(abs, filepath.Ext(abs)) + "-vault", register: rad.New()}
	raw, err := os.ReadFile(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", abs, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or move the file away to start a new register", abs)
	}
	loaded, err := decode(raw)
	if err != nil {
		return nil, fmt.Errorf("the data file %s cannot be used: %w. Nothing has been changed; restore your backup copy, or move the file away to start a new register", abs, err)
	}
	s.register = loaded
	return s, nil
}

func decode(raw []byte) (*rad.Register, error) {
	r := &rad.Register{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(r); err != nil {
		return nil, fmt.Errorf("it is not a complete register file (%v)", err)
	}
	r.Normalise()
	if err := r.CheckLoaded(); err != nil {
		return nil, err
	}
	return r, nil
}

// Path is the data file, shown at startup and in the interface.
func (s *Store) Path() string { return s.path }

// VaultDir is the folder the vault files live in.
func (s *Store) VaultDir() string { return s.vault }

// Read runs fn under a read lock. fn must not keep or change the register.
func (s *Store) Read(fn func(r *rad.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn on a copy, saves the copy, and only then makes it current. If
// fn or the save fails, memory and disk both keep what they had.
func (s *Store) Write(fn func(r *rad.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.register)
	if err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	next, err := decode(raw)
	if err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	if err := fn(next); err != nil {
		return err
	}
	out, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	if err := atomicWrite(s.path, append(out, '\n')); err != nil {
		return err
	}
	s.register = next
	return nil
}

// PutVaultFile stores a document's bytes under their SHA-256 and returns the
// hash. The same file filed twice is stored once.
func (s *Store) PutVaultFile(raw []byte, ext string) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("the file is empty")
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if err := os.MkdirAll(s.vault, 0o700); err != nil {
		return "", fmt.Errorf("could not create the vault folder %s: %w", s.vault, err)
	}
	target := filepath.Join(s.vault, hash+strings.ToLower(ext))
	if existing, err := os.ReadFile(target); err == nil && bytes.Equal(existing, raw) {
		return hash, nil
	}
	return hash, atomicWrite(target, raw)
}

// RemoveVaultFile undoes PutVaultFile when the register could not be saved,
// unless another document still points at the same file.
func (s *Store) RemoveVaultFile(hash, ext string) {
	inUse := false
	s.Read(func(r *rad.Register) {
		for _, v := range r.Vault {
			inUse = inUse || v.SHA256 == hash
		}
	})
	if !inUse {
		_ = os.Remove(filepath.Join(s.vault, hash+strings.ToLower(ext)))
	}
}

// ReadVaultFile returns a document's bytes and whether they still hash to the
// recorded SHA-256.
func (s *Store) ReadVaultFile(v rad.VaultDoc) ([]byte, string) {
	raw, err := os.ReadFile(filepath.Join(s.vault, v.StoredName()))
	if err != nil {
		return nil, rad.IntegrityMissing
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != v.SHA256 {
		return raw, rad.IntegrityAltered
	}
	return raw, rad.IntegrityOK
}

// Integrity re-hashes every vault file.
// shortcut: hashes every file on every read; fine for a clinic's few dozen scans, cache by mtime if a vault grows to hundreds of large files.
func (s *Store) Integrity(docs []rad.VaultDoc) map[int]string {
	out := map[int]string{}
	for _, v := range docs {
		_, out[v.ID] = s.ReadVaultFile(v)
	}
	return out
}

func atomicWrite(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", path, err)
	}
	name := tmp.Name()
	defer os.Remove(name) // harmless once renamed
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", name, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", name, err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("could not replace %s: %w", path, err)
	}
	return nil
}
