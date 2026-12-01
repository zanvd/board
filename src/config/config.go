package config

import (
	"errors"
	"fmt"
)

// ErrInvalid marks a stored setting that can't be parsed.
var ErrInvalid = errors.New("invalid setting")

// Keys of the settings rows. The values are stored as text.
const (
	keyCheckUpdatesOnStartup = "check_updates_on_startup"
)

type Settings struct {
	// CheckUpdatesOnStartup turns the update check on app start on or off.
	CheckUpdatesOnStartup bool
}

func defaults() Settings {
	return Settings{CheckUpdatesOnStartup: true}
}

type Store interface {
	GetSetting(key string) (value string, ok bool, err error)
	SetSetting(key, value string) error
}

func Load(s Store) (Settings, error) {
	out := defaults()

	raw, ok, err := s.GetSetting(keyCheckUpdatesOnStartup)
	if err != nil {
		return Settings{}, fmt.Errorf("load setting %q: %w", keyCheckUpdatesOnStartup, err)
	}
	if ok {
		v, err := parseBool(raw)
		if err != nil {
			// Name the table and row, so a broken value can be found and fixed by hand.
			return Settings{}, fmt.Errorf("settings table, row %q: %w", keyCheckUpdatesOnStartup, err)
		}
		out.CheckUpdatesOnStartup = v
	}
	return out, nil
}

func Save(s Store, settings Settings) error {
	if err := s.SetSetting(keyCheckUpdatesOnStartup, formatBool(settings.CheckUpdatesOnStartup)); err != nil {
		return fmt.Errorf("save setting %q: %w", keyCheckUpdatesOnStartup, err)
	}
	return nil
}

func parseBool(s string) (bool, error) {
	switch s {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%w: value %q, want \"true\" or \"false\"", ErrInvalid, s)
}

func formatBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
