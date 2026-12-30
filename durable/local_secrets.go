package durable

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// One independent ciphertext per provider. The key lives outside the database
// backup, under the runtime user's private configuration directory.
type localSecrets struct {
	mu          sync.Mutex
	dir, keyDir string
	roots       map[string]string
	rootsFn     func() []string
}

func (s *localSecrets) file(id string) string {
	return filepath.Join(s.dir, fmt.Sprintf("%x.enc", sha256.Sum256([]byte(id))))
}

func (s *localSecrets) checkDir(dir string, create bool) error {
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || !privateMode(st) {
		return errors.New("credential directory must be a private directory")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if s.rootsFn != nil {
		for _, root := range s.rootsFn() {
			if rel, err := filepath.Rel(root, real); err == nil && filepath.IsLocal(rel) {
				return errors.New("credential directory must not be inside the workspace")
			}
		}
		return nil
	}
	for _, root := range s.roots {
		if rel, err := filepath.Rel(root, real); err == nil && filepath.IsLocal(rel) {
			return errors.New("credential directory must not be inside the workspace")
		}
	}
	return nil
}

func privateMode(st os.FileInfo) bool {
	return runtime.GOOS == "windows" || st.Mode().Perm()&0077 == 0
}

func readPrivate(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || !privateMode(st) {
		return nil, errors.New("insecure credential file permissions")
	}
	return os.ReadFile(path)
}

func writePrivate(path string, data []byte, replace bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if replace {
		return os.Rename(f.Name(), path)
	}
	// Publish a complete master key without ever replacing another process's key.
	return os.Link(f.Name(), path)
}

func (s *localSecrets) aead(create bool) (cipher.AEAD, error) {
	if err := s.checkDir(s.keyDir, create); err != nil {
		return nil, err
	}
	path := filepath.Join(s.keyDir, "master.key")
	key, err := readPrivate(path)
	if create && os.IsNotExist(err) {
		entries, e := os.ReadDir(s.dir)
		if e != nil {
			return nil, e
		}
		for _, entry := range entries {
			if filepath.Ext(entry.Name()) == ".enc" {
				return nil, errors.New("master key is missing; restore it from a backup")
			}
		}
		key = make([]byte, 32)
		rand.Read(key)
		err = writePrivate(path, key, false)
		if os.IsExist(err) {
			key, err = readPrivate(path)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid master key format")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

const secretVersion = "brus-v1\x00"

func (s *localSecrets) Set(id string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkDir(s.dir, true); err != nil {
		return err
	}
	a, err := s.aead(true)
	if err != nil {
		return err
	}
	data := a.Seal([]byte(secretVersion), nil, value, []byte(secretVersion+id))
	return writePrivate(s.file(id), data, true)
}

func (s *localSecrets) Get(id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.checkDir(s.dir, false)
	var data []byte
	if err == nil {
		data, err = readPrivate(s.file(id))
	}
	if os.IsNotExist(err) {
		return nil, ErrSecretNotFound
	}
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(data, []byte(secretVersion)) {
		return nil, errors.New("unknown credential format")
	}
	a, err := s.aead(false)
	if err != nil {
		return nil, err
	}
	return a.Open(nil, nil, data[len(secretVersion):], []byte(secretVersion+id))
}

func (s *localSecrets) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.checkDir(s.dir, false)
	if err == nil {
		err = os.Remove(s.file(id))
	}
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
