package sqlitestore

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
)

const settingKey = "check_updates_on_startup"

func getSetting(t *testing.T, s *Store, key string) (string, bool) {
	t.Helper()
	v, ok, err := s.GetSetting(key)
	if err != nil {
		t.Fatal(err)
	}
	return v, ok
}

func setSetting(t *testing.T, s *Store, key, value string) {
	t.Helper()
	if err := s.SetSetting(key, value); err != nil {
		t.Fatal(err)
	}
}

func TestSettingMissing(t *testing.T) {
	t.Parallel()
	if v, ok := getSetting(t, newStore(t), settingKey); ok || v != "" {
		t.Errorf("missing key = %q, %v; want \"\", false", v, ok)
	}
}

func TestSetSettingOverwrites(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	for _, want := range []string{"false", "true", "false"} {
		setSetting(t, s, settingKey, want)
		if v, ok := getSetting(t, s, settingKey); !ok || v != want {
			t.Errorf("after set %q: %q, %v", want, v, ok)
		}
	}
	if n := count(t, s, "settings"); n != 1 {
		t.Errorf("settings rows = %d, want 1", n)
	}
}

func TestSettingValuesRoundTrip(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	for _, want := range []string{
		"",
		"  padded  ",
		"line one\nline two\n",
		`it's "quoted"`,
		"'; DROP TABLE settings; --",
		"ünïcödé ✓",
	} {
		setSetting(t, s, settingKey, want)
		if v, ok := getSetting(t, s, settingKey); !ok || v != want {
			t.Errorf("after set %q: %q, %v; want it back with ok", want, v, ok)
		}
	}
}

func TestSettingKeysAreIndependent(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	setSetting(t, s, "a", "1")
	setSetting(t, s, "b", "2")
	setSetting(t, s, "a", "3")
	if v, _ := getSetting(t, s, "a"); v != "3" {
		t.Errorf("a = %q, want 3", v)
	}
	if v, _ := getSetting(t, s, "b"); v != "2" {
		t.Errorf("b = %q, want 2", v)
	}
	if _, ok := getSetting(t, s, "A"); ok {
		t.Error("A is set, want keys to be case-sensitive")
	}
}

func TestSettingsSharedAndKept(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	a, b := openAt(t, path), openAt(t, path)
	setSetting(t, a, settingKey, "false")
	if v, _ := getSetting(t, b, settingKey); v != "false" {
		t.Errorf("other store reads %q, want false", v)
	}
	setSetting(t, b, settingKey, "true")
	if v, _ := getSetting(t, a, settingKey); v != "true" {
		t.Errorf("first store reads %q after the other wrote, want true", v)
	}

	a.Close()
	b.Close()
	if v, ok := getSetting(t, openAt(t, path), settingKey); !ok || v != "true" {
		t.Errorf("after reopen = %q, %v; want true", v, ok)
	}
}

func TestSettingsConcurrentWriters(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	stores := []*Store{openAt(t, path), openAt(t, path)}
	const perStore = 20
	var wg sync.WaitGroup
	var written []string
	for i, s := range stores {
		for j := range perStore {
			value := fmt.Sprintf("%d-%d", i, j)
			written = append(written, value)
			wg.Go(func() {
				if err := s.SetSetting(settingKey, value); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	v, ok := getSetting(t, stores[0], settingKey)
	if !ok || !slices.Contains(written, v) {
		t.Errorf("after concurrent writes = %q, %v; want one of the written values", v, ok)
	}
	if v2, _ := getSetting(t, stores[1], settingKey); v2 != v {
		t.Errorf("stores disagree: %q and %q", v, v2)
	}
	if n := count(t, stores[0], "settings"); n != 1 {
		t.Errorf("settings rows = %d, want 1", n)
	}
}

func TestSettingErrorsNameTheKey(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	s.Close()
	if _, ok, err := s.GetSetting(settingKey); err == nil || ok || !strings.Contains(err.Error(), settingKey) {
		t.Errorf("GetSetting on a closed store = %v, %v; want an error naming %q", ok, err, settingKey)
	}
	if err := s.SetSetting(settingKey, "true"); err == nil || !strings.Contains(err.Error(), settingKey) {
		t.Errorf("SetSetting on a closed store = %v; want an error naming %q", err, settingKey)
	}
}
