package tracker_test

import (
	"errors"
	"testing"

	"board/tracker"
)

func TestValidateKey(t *testing.T) {
	for key, ok := range map[string]bool{
		"AB": true, "PROJ": true, "A1": true, "ABCDEFGHIJ": true,
		"A": false, "ABCDEFGHIJK": false, "proj": false, "1AB": false, "": false, "A-B": false,
	} {
		err := tracker.ValidateKey(key)
		if ok && err != nil {
			t.Errorf("ValidateKey(%q) = %v, want nil", key, err)
		}
		if !ok && !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("ValidateKey(%q) = %v, want ErrInvalid", key, err)
		}
	}
}

func TestIDRoundTrip(t *testing.T) {
	id := tracker.FormatID("PROJ", 12)
	if id != "PROJ-12" {
		t.Fatalf("FormatID = %q", id)
	}
	key, n, err := tracker.ParseID(id)
	if err != nil || key != "PROJ" || n != 12 {
		t.Fatalf("ParseID = %q, %d, %v", key, n, err)
	}
}

func TestParseIDRejects(t *testing.T) {
	for _, id := range []string{"", "PROJ", "PROJ-", "PROJ-0", "PROJ-01", "proj-1", "P-1", "1AB-1", "PROJ-1x", "PROJ--1", "PROJ-99999999999999999999", " PROJ-1"} {
		if _, _, err := tracker.ParseID(id); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("ParseID(%q) = %v, want ErrInvalid", id, err)
		}
	}
}
