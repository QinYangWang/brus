package durable

import (
	"errors"
	"sync"
)

// SecretStore keeps API keys and subscription tokens outside provider metadata.
// Implementations must be safe for concurrent use.
type SecretStore interface {
	Set(key string, value []byte) error
	Get(key string) ([]byte, error)
	Delete(key string) error
}

// ErrSecretNotFound indicates that no credential is stored for the requested key.
var ErrSecretNotFound = errors.New("provider credentials not found")

// MemorySecretStore is an in-memory SecretStore for offline tests.
type MemorySecretStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

func NewMemorySecretStore() *MemorySecretStore {
	return &MemorySecretStore{m: map[string][]byte{}}
}

func (m *MemorySecretStore) Set(key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := append([]byte(nil), value...)
	m.m[key] = cp
	return nil
}

func (m *MemorySecretStore) Get(key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.m[key]
	if !ok {
		return nil, ErrSecretNotFound
	}
	return append([]byte(nil), v...), nil
}

func (m *MemorySecretStore) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, key)
	return nil
}

func isSecretMissing(err error) bool { return errors.Is(err, ErrSecretNotFound) }

func (s *providerStore) secretKey(id string) string { return "provider/" + id }

func (s *providerStore) storeSecret(id string, value []byte) error {
	if s.secrets == nil {
		return errors.New("credential store is not initialized")
	}
	if err := s.secrets.Set(s.secretKey(id), value); err != nil {
		return errors.New("cannot save provider credentials; check storage permissions and master key")
	}
	return nil
}
