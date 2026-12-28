package app

import (
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/difft"
)

func TestResolveWatcherForcedPoll(t *testing.T) {
	engine, binary, err := resolveWatcher(WatcherConfig{Engine: "poll"})
	if err != nil {
		t.Fatalf("resolveWatcher(poll): %v", err)
	}
	if engine != "poll" || binary != "" {
		t.Errorf("resolveWatcher(poll) = %q, %q; want poll, empty", engine, binary)
	}
}

func TestResolveWatcherMissingForcedBinary(t *testing.T) {
	_, _, err := resolveWatcher(WatcherConfig{
		Engine:        "watchexec",
		WatchexecPath: "/nonexistent/watchexec",
	})
	if err == nil {
		t.Fatal("resolveWatcher(watchexec, missing path) returned no error")
	}
	if !strings.Contains(err.Error(), "watchexec") {
		t.Errorf("error = %q, want a watchexec hint", err)
	}
}

func TestLoadConfigClampsPollIntervals(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Watcher.PollIntervalMS = 30000
	cfg.Watcher.PollIntervalMaxMS = 1000

	path := t.TempDir() + "/config.yaml"
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Watcher.PollIntervalMaxMS != loaded.Watcher.PollIntervalMS {
		t.Errorf("max interval = %d, want it clamped to %d",
			loaded.Watcher.PollIntervalMaxMS, loaded.Watcher.PollIntervalMS)
	}
	if loaded.Watcher.Engine != "auto" {
		t.Errorf("engine = %q, want auto", loaded.Watcher.Engine)
	}
}

func TestCompactionOptionsDefaultsAndClamping(t *testing.T) {
	opts, interval, err := compactionOptions(CompactionConfig{})
	if err != nil {
		t.Fatalf("compactionOptions(default): %v", err)
	}
	if interval != time.Hour {
		t.Errorf("interval = %s, want 1h", interval)
	}
	if opts.KeepAllFor != 24*time.Hour || opts.HourlyFor != 168*time.Hour {
		t.Errorf("retention defaults = %+v", opts)
	}

	clamped, _, err := compactionOptions(CompactionConfig{
		KeepAllFor: "24h",
		HourlyFor:  "1h",
		DailyFor:   "2h",
		MaxAge:     "1h",
	})
	if err != nil {
		t.Fatal(err)
	}
	if clamped.HourlyFor != 24*time.Hour {
		t.Errorf("hourly = %s, want it clamped to 24h", clamped.HourlyFor)
	}
	if clamped.DailyFor != 24*time.Hour {
		t.Errorf("daily = %s, want it clamped to 24h", clamped.DailyFor)
	}
	if clamped.MaxAge != 24*time.Hour {
		t.Errorf("maxAge = %s, want it clamped to 24h", clamped.MaxAge)
	}
}

func TestLoadConfigGitDefaultsAndValidation(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Git.Pull != "ff-only" || cfg.Git.Merge != "squash" || !cfg.Git.FetchPrune {
		t.Errorf("git defaults = %+v", cfg.Git)
	}
	if cfg.Git.GraphLimit != 200 || cfg.Git.OutputLimit != defaultGitOutputLimit ||
		cfg.Git.OutputPreviewLimit != defaultGitPreviewLimit {
		t.Errorf("git limits = %+v", cfg.Git)
	}
	if timeout, err := time.ParseDuration(cfg.Git.Timeout); err != nil || timeout != 2*time.Minute {
		t.Errorf("git timeout = %q, %v; want 2m", cfg.Git.Timeout, err)
	}

	path := t.TempDir() + "/config.yaml"
	cfg.Git.Pull = "merge"
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "git.pull") {
		t.Errorf("invalid pull error = %v", err)
	}

	cfg = DefaultConfig()
	cfg.Git.Timeout = "soon"
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "git.timeout") {
		t.Errorf("invalid timeout error = %v", err)
	}
}

func TestLoadConfigNormalizesDiffTabWidth(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Diff.TabWidth != difft.DefaultTabWidth {
		t.Errorf("default tab width = %d, want %d", cfg.Diff.TabWidth, difft.DefaultTabWidth)
	}

	path := t.TempDir() + "/config.yaml"
	cfg.Diff.TabWidth = 0
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Diff.TabWidth != difft.DefaultTabWidth {
		t.Errorf("zero tab width = %d, want %d", loaded.Diff.TabWidth, difft.DefaultTabWidth)
	}

	cfg.Diff.TabWidth = 2
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Diff.TabWidth != 2 {
		t.Errorf("configured tab width = %d, want 2", loaded.Diff.TabWidth)
	}
}

func TestLoadConfigRejectsInvalidCompactionDuration(t *testing.T) {
	cfg := DefaultConfig()
	cfg.History.Compaction.KeepAllFor = "daily"

	path := t.TempDir() + "/config.yaml"
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("LoadConfig accepted an invalid duration")
	}
}

func TestLoadConfigCheckForUpdatesDefaultAndPersistence(t *testing.T) {
	if !DefaultConfig().CheckForUpdates {
		t.Fatal("default checkForUpdates must be true")
	}
	path := t.TempDir() + "/config.yaml"
	cfg := DefaultConfig()
	cfg.CheckForUpdates = false
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CheckForUpdates {
		t.Fatal("explicit checkForUpdates=false was not preserved")
	}
}
