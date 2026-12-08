package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type PlanStore struct {
	mu  sync.Mutex
	dir string
}

func defaultDataDir() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(cfgDir, "Satisplanner"), nil
}

func NewPlanStore(dir string) *PlanStore {
	return &PlanStore{dir: dir}
}

func (s *PlanStore) Dir() string {
	return s.dir
}

func (s *PlanStore) PlanPath() string {
	return filepath.Join(s.dir, "plan.json")
}

func validatePlanJSON(data []byte) error {
	var envelope struct {
		Outposts []json.RawMessage `json:"outposts"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if len(envelope.Outposts) == 0 {
		return errors.New("plan JSON must contain a non-empty outposts array")
	}
	return nil
}

func (s *PlanStore) Load() ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.PlanPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if err := validatePlanJSON(data); err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func (s *PlanStore) Save(data []byte) error {
	if err := validatePlanJSON(data); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}

	tmp, err := os.CreateTemp(s.dir, "plan.json.tmp.*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp plan: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp plan: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp plan: %w", err)
	}

	target := s.PlanPath()
	if err := os.Rename(tmpPath, target); err != nil {
		// Windows fallback if destination exists with restrictive attributes
		_ = os.Remove(target)
		if retryErr := os.Rename(tmpPath, target); retryErr != nil {
			return fmt.Errorf("replace plan file: %w", retryErr)
		}
	}

	cleanup = false
	return nil
}
