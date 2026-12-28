package updater

import (
	"testing"
	"time"
)

func TestDueAndNextDue(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if !Due(time.Time{}, now) {
		t.Fatal("zero last check must be due")
	}
	if !Due(now.Add(-Interval), now) {
		t.Fatal("exactly one interval must be due")
	}
	if Due(now.Add(-Interval+time.Second), now) {
		t.Fatal("less than one interval must not be due")
	}
	if got := NextDue(time.Time{}, now); !got.Equal(now) {
		t.Fatalf("NextDue(zero) = %v, want %v", got, now)
	}
	if got := NextDue(now, now.Add(time.Hour)); !got.Equal(now.Add(Interval)) {
		t.Fatalf("NextDue = %v, want %v", got, now.Add(Interval))
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v2.0.1", "2.0.0", 1},
		{"2.0.1", "v2.0.1", 0},
		{"2.0.1", "2.0.2", -1},
		{"2.1.0-rc1", "2.1.0", -1},
		{"2.1", "2.0.9", 1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestReconciledUsesRunningVersion(t *testing.T) {
	state := State{Self: SelfStatus{
		ReleaseVerified: true,
		Current:         "2.0.0",
		Available:       true,
		Version:         "2.0.1",
	}}
	next := state.Reconciled("2.0.1")
	if next.Self.Current != "2.0.1" {
		t.Fatalf("current = %q, want 2.0.1", next.Self.Current)
	}
	if next.Self.ReleaseVerified {
		t.Fatal("persisted release version differs from running version")
	}
	if next.Self.Available {
		t.Fatal("available version must not be newer than running version")
	}
}
