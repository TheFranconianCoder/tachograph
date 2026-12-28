// Package updater checks GitHub Releases for Tachograph updates and drives the
// native Wails self-updater.
package updater

import (
	"strconv"
	"strings"
	"time"
)

// Interval is how often the background update check runs.
const Interval = 6 * time.Hour

// SelfStatus describes the running Tachograph binary and its update state.
type SelfStatus struct {
	ReleaseVerified bool
	Current         string
	Available       bool
	Version         string
	ReleaseURL      string
	Notes           string
	PublishedAt     string
	AssetName       string
}

// State is persisted to the per-user state directory.
type State struct {
	LastCheck time.Time
	Self      SelfStatus
	LastError string
}

// UpdateCount is the number of available Tachograph updates (zero or one).
func (s State) UpdateCount() int {
	if s.Self.Available {
		return 1
	}

	return 0
}

// Reconciled returns the state with self-update fields evaluated against the
// running binary version.
func (s State) Reconciled(currentVersion string) State {
	out := s
	out.Self.ReleaseVerified = s.Self.ReleaseVerified && CompareVersions(s.Self.Current, currentVersion) == 0
	out.Self.Current = currentVersion
	if out.Self.Available && CompareVersions(out.Self.Version, currentVersion) <= 0 {
		out.Self.Available = false
	}

	return out
}

// Due reports whether a check should run now.
func Due(lastCheck, now time.Time) bool {
	if lastCheck.IsZero() {
		return true
	}

	return now.Sub(lastCheck) >= Interval
}

// NextDue returns the next scheduled background check time.
func NextDue(lastCheck, now time.Time) time.Time {
	if lastCheck.IsZero() {
		return now
	}

	return lastCheck.Add(Interval)
}

// CompareVersions compares two semantic version strings.
func CompareVersions(a, b string) int {
	amaj, amin, apatch, apre := parseVersion(a)
	bmaj, bmin, bpatch, bpre := parseVersion(b)
	for _, pair := range [][2]int{{amaj, bmaj}, {amin, bmin}, {apatch, bpatch}} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	if apre == bpre {
		return 0
	}
	if apre == "" {
		return 1
	}
	if bpre == "" {
		return -1
	}
	if apre < bpre {
		return -1
	}

	return 1
}

func parseVersion(value string) (int, int, int, string) {
	value = strings.TrimSpace(strings.TrimPrefix(value, "v"))
	core, pre, _ := strings.Cut(value, "-")
	core, _, _ = strings.Cut(core, "+")
	parts := strings.Split(core, ".")
	nums := [3]int{}
	for i := 0; i < len(parts) && i < 3; i++ {
		parsed, err := strconv.Atoi(parts[i])
		if err != nil {
			continue
		}
		nums[i] = parsed
	}

	return nums[0], nums[1], nums[2], pre
}
