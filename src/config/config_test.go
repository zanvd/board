package config

import (
	"errors"
	"strings"
	"testing"
)

type mapStore struct {
	rows   map[string]string
	getErr error
	setErr error
}

func newMapStore() *mapStore {
	return &mapStore{rows: map[string]string{}}
}

func (m *mapStore) GetSetting(key string) (string, bool, error) {
	if m.getErr != nil {
		return "", false, m.getErr
	}
	v, ok := m.rows[key]
	return v, ok, nil
}

func (m *mapStore) SetSetting(key, value string) error {
	if m.setErr != nil {
		return m.setErr
	}
	m.rows[key] = value
	return nil
}

func TestLoadMissingKeysGiveDefaults(t *testing.T) {
	got, err := Load(newMapStore())
	if err != nil {
		t.Fatal(err)
	}
	if got != defaults() {
		t.Errorf("Load() = %+v, want defaults %+v", got, defaults())
	}
	if !got.CheckUpdatesOnStartup {
		t.Error("CheckUpdatesOnStartup defaults to false, want true")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	s := newMapStore()
	for _, want := range []Settings{
		{CheckUpdatesOnStartup: false},
		{CheckUpdatesOnStartup: true},
		{CheckUpdatesOnStartup: false},
	} {
		if err := Save(s, want); err != nil {
			t.Fatal(err)
		}
		got, err := Load(s)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Load() after Save(%+v) = %+v", want, got)
		}
	}
	if raw := s.rows[keyCheckUpdatesOnStartup]; raw != "false" {
		t.Errorf("stored value = %q, want \"false\"", raw)
	}
}

func TestLoadHandEditedRows(t *testing.T) {
	for raw, want := range map[string]bool{"true": true, "false": false} {
		s := newMapStore()
		s.rows["check_updates_on_startup"] = raw

		got, err := Load(s)
		if err != nil {
			t.Fatalf("Load() with %q: %v", raw, err)
		}
		if got.CheckUpdatesOnStartup != want {
			t.Errorf("Load() with %q = %v, want %v", raw, got.CheckUpdatesOnStartup, want)
		}
	}
}

func TestLoadInvalidValueIsErrInvalidAndNamesKey(t *testing.T) {
	for _, raw := range []string{"yes", "1", "TRUE", ""} {
		s := newMapStore()
		s.rows[keyCheckUpdatesOnStartup] = raw

		_, err := Load(s)
		if err == nil {
			t.Errorf("Load() with %q: no error, want one", raw)
			continue
		}
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("Load() with %q: error %v does not wrap ErrInvalid", raw, err)
		}
		if !strings.Contains(err.Error(), "settings") || !strings.Contains(err.Error(), keyCheckUpdatesOnStartup) {
			t.Errorf("Load() with %q: error %q does not name the table and row", raw, err)
		}
	}
}

func TestLoadStoreErrorIsReturned(t *testing.T) {
	boom := errors.New("boom")
	s := newMapStore()
	s.getErr = boom
	if _, err := Load(s); !errors.Is(err, boom) {
		t.Errorf("Load() error = %v, want it to wrap %v", err, boom)
	}
}

func TestSaveStoreErrorIsReturned(t *testing.T) {
	boom := errors.New("boom")
	s := newMapStore()
	s.setErr = boom
	if err := Save(s, defaults()); !errors.Is(err, boom) {
		t.Errorf("Save() error = %v, want it to wrap %v", err, boom)
	}
}
