package mcpapp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	confirmTTL            = 120 * time.Second
	confirmPrefix         = "cfm1."
	maxConfirmEntries     = 256
	confirmStoreVersion   = 1
	confirmTokensFilename = ".confirm-tokens.json"
	confirmLockFilename   = ".confirm-tokens.lock"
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

type persistedConfirmEntry struct {
	Token     string    `json:"token"`
	Action    string    `json:"action"`
	DocID     string    `json:"docId"`
	TargetID  string    `json:"targetId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type persistedConfirmState struct {
	Version int                     `json:"version"`
	Entries []persistedConfirmEntry `json:"entries"`
}

type confirmStore struct {
	mu        sync.Mutex
	now       func() time.Time
	dataDir   string
	statePath string
	lockPath  string
	entries   map[string]confirmEntry
	byTarget  map[confirmTarget]string
}

func newConfirmStore() *confirmStore {
	return newPersistentConfirmStore("")
}

func newPersistentConfirmStore(dataDir string) *confirmStore {
	cs := &confirmStore{
		now:      time.Now,
		entries:  make(map[string]confirmEntry),
		byTarget: make(map[confirmTarget]string),
	}
	if strings.TrimSpace(dataDir) != "" {
		if abs, err := filepath.Abs(dataDir); err == nil {
			cs.dataDir = abs
		} else {
			cs.dataDir = filepath.Clean(dataDir)
		}
		cs.statePath = filepath.Join(cs.dataDir, confirmTokensFilename)
		cs.lockPath = filepath.Join(cs.dataDir, confirmLockFilename)
	}
	return cs
}

func (s *confirmStore) deleteLocked(token string, entry confirmEntry) {
	delete(s.entries, token)
	if s.byTarget[entry.target] == token {
		delete(s.byTarget, entry.target)
	}
}

func (s *confirmStore) pruneLocked(now time.Time) bool {
	changed := false
	for tok, entry := range s.entries {
		if !now.Before(entry.expiresAt) {
			s.deleteLocked(tok, entry)
			changed = true
		}
	}
	return changed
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

func (s *confirmStore) loadLocked() error {
	s.entries = make(map[string]confirmEntry)
	s.byTarget = make(map[confirmTarget]string)
	data, err := os.ReadFile(s.statePath)
	if errors.Is(err, os.ErrNotExist) || len(data) == 0 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read confirm token store: %w", err)
	}
	var state persistedConfirmState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("parse confirm token store: %w", err)
	}
	for _, item := range state.Entries {
		if item.Token == "" || !strings.HasPrefix(item.Token, confirmPrefix) {
			continue
		}
		target := confirmTarget{action: item.Action, docID: item.DocID, targetID: item.TargetID}
		if prevTok, exists := s.byTarget[target]; exists {
			if prev, ok := s.entries[prevTok]; ok && !item.ExpiresAt.After(prev.expiresAt) {
				continue
			}
			delete(s.entries, prevTok)
		}
		s.entries[item.Token] = confirmEntry{target: target, expiresAt: item.ExpiresAt}
		s.byTarget[target] = item.Token
	}
	for len(s.entries) > maxConfirmEntries {
		s.evictEarliestLocked()
	}
	return nil
}

func (s *confirmStore) saveLocked() error {
	items := make([]persistedConfirmEntry, 0, len(s.entries))
	for tok, entry := range s.entries {
		items = append(items, persistedConfirmEntry{
			Token:     tok,
			Action:    entry.target.action,
			DocID:     entry.target.docID,
			TargetID:  entry.target.targetID,
			ExpiresAt: entry.expiresAt.UTC(),
		})
	}
	payload, err := json.Marshal(persistedConfirmState{
		Version: confirmStoreVersion,
		Entries: items,
	})
	if err != nil {
		return fmt.Errorf("encode confirm token store: %w", err)
	}
	tmp, err := os.CreateTemp(s.dataDir, ".confirm-tokens-*.tmp")
	if err != nil {
		return fmt.Errorf("create confirm token temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod confirm token temp file: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write confirm token temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync confirm token temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close confirm token temp file: %w", err)
	}
	if err := os.Rename(tmpPath, s.statePath); err != nil {
		return fmt.Errorf("replace confirm token store: %w", err)
	}
	cleanup = false
	return nil
}

func (s *confirmStore) withLock(fn func() (bool, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dataDir == "" {
		_, err := fn()
		return err
	}
	if err := os.MkdirAll(s.dataDir, 0700); err != nil {
		return fmt.Errorf("create confirm token directory: %w", err)
	}
	lockFile, err := os.OpenFile(s.lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open confirm token lock: %w", err)
	}
	defer lockFile.Close()
	for {
		err = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("lock confirm token store: %w", err)
	}
	defer func() { _ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN) }()

	if err := s.loadLocked(); err != nil {
		return err
	}
	dirty, opErr := fn()
	if dirty {
		if saveErr := s.saveLocked(); saveErr != nil {
			if opErr != nil {
				return errors.Join(opErr, saveErr)
			}
			return saveErr
		}
	}
	return opErr
}

func (s *confirmStore) Issue(action, docID, targetID string) (string, time.Time, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("generate confirm token: %w", err)
	}
	token := confirmPrefix + hex.EncodeToString(raw[:])
	target := confirmTarget{action: action, docID: docID, targetID: targetID}

	var expiresAt time.Time
	err := s.withLock(func() (bool, error) {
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
		expiresAt = now.Add(confirmTTL)
		s.entries[token] = confirmEntry{
			target:    target,
			expiresAt: expiresAt,
		}
		s.byTarget[target] = token
		return true, nil
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

func (s *confirmStore) Consume(token, action, docID, targetID string) error {
	if token == "" || !strings.HasPrefix(token, confirmPrefix) {
		return fmt.Errorf("%w: confirmToken must start with %q", ErrConfirmationRequired, confirmPrefix)
	}

	return s.withLock(func() (bool, error) {
		now := s.now()
		entry, ok := s.entries[token]
		if !ok {
			dirty := s.pruneLocked(now)
			return dirty, fmt.Errorf("%w: unknown or already used confirmToken", ErrConfirmationRequired)
		}
		if !now.Before(entry.expiresAt) {
			s.deleteLocked(token, entry)
			s.pruneLocked(now)
			return true, fmt.Errorf("%w: confirmToken expired", ErrConfirmationRequired)
		}
		want := confirmTarget{action: action, docID: docID, targetID: targetID}
		if entry.target != want {
			return false, fmt.Errorf("%w: confirmToken does not match target", ErrConfirmationRequired)
		}
		s.deleteLocked(token, entry)
		s.pruneLocked(now)
		return true, nil
	})
}
