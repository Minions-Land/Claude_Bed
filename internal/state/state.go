package state

import (
	"encoding/json"
	"errors"
	"os"
)

type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	PairedAt int64  `json:"paired_at"`
	LastSeen int64  `json:"last_seen"`
}

type State struct {
	Enabled       bool     `json:"enabled"`
	Port          int      `json:"port"`
	AutoStart     bool     `json:"auto_start"`
	PairedDevices []Device `json:"paired_devices"`
	QuickActions  []string `json:"quick_actions"`
}

func Default() *State {
	return &State{
		Enabled:      true,
		Port:         7823,
		AutoStart:    true,
		QuickActions: []string{"continue", "yes", "no", "Esc", "/compact"},
	}
}

func Load(path string) (*State, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, err
	}
	s := &State{}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *State) Save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}
