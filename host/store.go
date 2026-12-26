package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Store keeps the pairing code and the trusted devices (only token hashes on disk).
type Store struct {
	mu      sync.Mutex
	path    string
	Trusted map[string]Device `json:"trusted"` // sha256(token) -> device
	code    string
	codeAt  time.Time
	fails   []time.Time
}

type Device struct {
	Name  string    `json:"name"`
	Added time.Time `json:"added"`
	Last  time.Time `json:"last"`
}

func dataDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	p := filepath.Join(d, "PlayBridge")
	os.MkdirAll(p, 0o700)
	return p
}

func loadStore() *Store {
	s := &Store{path: filepath.Join(dataDir(), "trusted.json"), Trusted: map[string]Device{}}
	if b, err := os.ReadFile(s.path); err == nil {
		json.Unmarshal(b, s)
		if s.Trusted == nil {
			s.Trusted = map[string]Device{}
		}
	}
	s.newCode()
	return s
}

func (s *Store) save() {
	b, _ := json.MarshalIndent(s, "", " ")
	os.WriteFile(s.path, b, 0o600)
}

func (s *Store) newCode() {
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	s.code = fmt.Sprintf("%04d", n.Int64())
	s.codeAt = time.Now()
}

// Code returns the current 4-digit pairing code (rotates every 5 minutes).
func (s *Store) Code() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.codeAt) > 5*time.Minute {
		s.newCode()
	}
	return s.code
}

func hashTok(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

// Auth checks a saved token, or a pairing code (then issues a new token).
func (s *Store) Auth(token, code, name string) (newToken string, ok bool, err string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token != "" {
		h := hashTok(token)
		if d, found := s.Trusted[h]; found {
			d.Last = time.Now()
			s.Trusted[h] = d
			s.save()
			return "", true, ""
		}
		if code == "" {
			return "", false, "unpaired"
		}
	}
	// rate limit: 5 wrong codes per minute
	now := time.Now()
	recent := s.fails[:0]
	for _, f := range s.fails {
		if now.Sub(f) < time.Minute {
			recent = append(recent, f)
		}
	}
	s.fails = recent
	if len(s.fails) >= 5 {
		return "", false, "too many tries"
	}
	if time.Since(s.codeAt) > 5*time.Minute {
		s.newCode()
	}
	if code == "" || code != s.code {
		s.fails = append(s.fails, now)
		return "", false, "bad code"
	}
	b := make([]byte, 24)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	if name == "" {
		name = "گوشی"
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	s.Trusted[hashTok(tok)] = Device{Name: name, Added: now, Last: now}
	s.save()
	s.newCode() // one-time
	return tok, true, ""
}

func (s *Store) Forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Trusted, id)
	s.save()
}

func (s *Store) List() map[string]Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]Device{}
	for k, v := range s.Trusted {
		out[k[:16]] = v
	}
	return out
}

func (s *Store) ForgetPrefix(p string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.Trusted {
		if len(p) >= 8 && len(k) >= len(p) && k[:len(p)] == p {
			delete(s.Trusted, k)
		}
	}
	s.save()
}
