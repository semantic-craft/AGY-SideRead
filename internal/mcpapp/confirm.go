package mcpapp

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	confirmTTL        = 120 * time.Second
	confirmPrefix     = "cfm1."
	maxConfirmEntries = 256
)

var (
	ErrInvalidInput         = errors.New("invalid input")
	ErrNotFound             = errors.New("not found")
	ErrPolicyDenied         = errors.New("policy denied")
	ErrConfirmationRequired = errors.New("confirmation required")
)

type confirmTarget struct {
	action   string
	docID    string
	targetID string
}

type confirmEntry struct {
	target    confirmTarget
	expiresAt time.Time
}

type confirmStore struct {
	mu       sync.Mutex
	now      func() time.Time
	entries  map[string]confirmEntry
	byTarget map[confirmTarget]string
}

func newConfirmStore() *confirmStore {
	return &confirmStore{
		now:      time.Now,
		entries:  make(map[string]confirmEntry),
		byTarget: make(map[confirmTarget]string),
	}
}

func (s *confirmStore) deleteLocked(token string, entry confirmEntry) {
	delete(s.entries, token)
	if s.byTarget[entry.target] == token {
		delete(s.byTarget, entry.target)
	}
}

func (s *confirmStore) pruneLocked(now time.Time) {
	for tok, entry := range s.entries {
		if !now.Before(entry.expiresAt) {
			s.deleteLocked(tok, entry)
		}
	}
}

func (s *confirmStore) evictEarliestLocked() {
	var victimTok string
	var victimEntry confirmEntry
	first := true
	for tok, entry := range s.entries {
		if first || entry.expiresAt.Before(victimEntry.expiresAt) || (entry.expiresAt.Equal(victimEntry.expiresAt) && tok < victimTok) {
			first = false
			victimTok = tok
			victimEntry = entry
		}
	}
	if !first {
		s.deleteLocked(victimTok, victimEntry)
	}
}

func (s *confirmStore) Issue(action, docID, targetID string) (string, time.Time, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("generate confirm token: %w", err)
	}
	token := confirmPrefix + hex.EncodeToString(raw[:])
	target := confirmTarget{action: action, docID: docID, targetID: targetID}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	if prevTok, ok := s.byTarget[target]; ok {
		if prevEntry, exists := s.entries[prevTok]; exists {
			s.deleteLocked(prevTok, prevEntry)
		} else {
			delete(s.byTarget, target)
		}
	}
	for len(s.entries) >= maxConfirmEntries {
		s.evictEarliestLocked()
	}
	expiresAt := now.Add(confirmTTL)
	s.entries[token] = confirmEntry{
		target:    target,
		expiresAt: expiresAt,
	}
	s.byTarget[target] = token
	return token, expiresAt, nil
}

func (s *confirmStore) Consume(token, action, docID, targetID string) error {
	if token == "" || !strings.HasPrefix(token, confirmPrefix) {
		return fmt.Errorf("%w: confirmToken must start with %q", ErrConfirmationRequired, confirmPrefix)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	entry, ok := s.entries[token]
	if !ok {
		s.pruneLocked(now)
		return fmt.Errorf("%w: unknown or already used confirmToken", ErrConfirmationRequired)
	}
	if !now.Before(entry.expiresAt) {
		s.deleteLocked(token, entry)
		s.pruneLocked(now)
		return fmt.Errorf("%w: confirmToken expired", ErrConfirmationRequired)
	}
	want := confirmTarget{action: action, docID: docID, targetID: targetID}
	if entry.target != want {
		return fmt.Errorf("%w: confirmToken does not match target", ErrConfirmationRequired)
	}
	s.deleteLocked(token, entry)
	return nil
}
