package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

type Device struct {
	ID       string
	Name     string
	Hash     string // sha256(token) hex
	IssuedAt int64
	LastSeen int64
}

type Registry struct {
	mu     sync.RWMutex
	byHash map[string]*Device
}

func NewRegistry() *Registry {
	return &Registry{byHash: make(map[string]*Device)}
}

func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (r *Registry) Issue(name string) (token string, deviceID string, err error) {
	token, err = randHex(32)
	if err != nil {
		return
	}
	deviceID, err = randHex(8)
	if err != nil {
		return
	}
	h := sha256.Sum256([]byte(token))
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byHash[hex.EncodeToString(h[:])] = &Device{
		ID:       deviceID,
		Name:     name,
		Hash:     hex.EncodeToString(h[:]),
		IssuedAt: time.Now().Unix(),
	}
	return
}

func (r *Registry) Verify(token string) (*Device, bool) {
	h := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(h[:])
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.byHash[key]
	if ok {
		d.LastSeen = time.Now().Unix()
	}
	return d, ok
}

func (r *Registry) Revoke(deviceID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, d := range r.byHash {
		if d.ID == deviceID {
			delete(r.byHash, k)
			return true
		}
	}
	return false
}

func (r *Registry) List() []*Device {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Device, 0, len(r.byHash))
	for _, d := range r.byHash {
		out = append(out, d)
	}
	return out
}
