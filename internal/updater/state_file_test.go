package updater

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileStateRepositoryRoundTripAndFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "updates.json")
	repo := NewFileStateRepository(path)
	if empty := repo.Load(); !empty.LastCheck.IsZero() || empty.Self.Available {
		t.Fatalf("missing file should load empty state: %+v", empty)
	}
	when := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	want := State{
		LastCheck: when,
		Self: SelfStatus{
			ReleaseVerified: true,
			Current:         "2.0.0",
			Available:       true,
			Version:         "2.0.1",
			ReleaseURL:      "https://example.invalid/release",
			Notes:           "changes",
			PublishedAt:     "2026-12-24T00:00:00Z",
			AssetName:       "tachograph-linux-amd64",
		},
		LastError: "some error",
	}
	if err := repo.Save(want); err != nil {
		t.Fatal(err)
	}
	if got := repo.Load(); !got.LastCheck.Equal(when) || got.LastError != want.LastError || got.Self != want.Self {
		t.Fatalf("roundtrip mismatch:\n got %+v\nwant %+v", got, want)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fallback := repo.Load(); !fallback.LastCheck.IsZero() || fallback.Self.Available {
		t.Fatalf("corrupt file should load empty state: %+v", fallback)
	}
}
