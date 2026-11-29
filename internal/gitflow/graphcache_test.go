package gitflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraphCacheIncremental(t *testing.T) {
	fx := newFixture(t)
	cacheDir := t.TempDir()
	engine := NewEngine(Options{CacheDir: cacheDir})
	ctx := t.Context()

	first, err := engine.Graph(ctx, fx.main, 100, 0)
	if err != nil {
		t.Fatalf("Graph(first): %v", err)
	}
	commonDir := strings.TrimSpace(git(t, fx.main, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	cachePath := filepath.Join(cacheDir, ProjectID(commonDir)+"-graph-v1.json")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("cache file: %v", err)
	}
	var cache graphCache
	if err := json.Unmarshal(data, &cache); err != nil {
		t.Fatalf("decode cache: %v", err)
	}
	if len(cache.Commits) == 0 {
		t.Fatal("cache has no commits")
	}
	// Mark an old commit. A refresh that really reads only new commits keeps
	// the marker; a full reload would overwrite the subject.
	cache.Commits[len(cache.Commits)-1].Subject = "cached marker"
	data, err = json.Marshal(&cache)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(fx.feature, "cached.txt"), "cached\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "new commit for the cache")
	head := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))

	second, err := engine.Graph(ctx, fx.main, 100, 0)
	if err != nil {
		t.Fatalf("Graph(second): %v", err)
	}
	if len(second.Commits) != len(first.Commits)+1 {
		t.Errorf("commit count = %d, want %d", len(second.Commits), len(first.Commits)+1)
	}
	if len(second.Commits) == 0 || second.Commits[0].Hash != head {
		t.Errorf("newest commit = %+v, want %s", second.Commits, head)
	}
	cachedMarker := false
	for _, commit := range second.Commits {
		if commit.Subject == "cached marker" {
			cachedMarker = true
		}
	}
	if !cachedMarker {
		t.Error("the old commit was reloaded instead of read from the cache")
	}

	restarted := NewEngine(Options{CacheDir: cacheDir})
	third, err := restarted.Graph(ctx, fx.main, 100, 0)
	if err != nil {
		t.Fatalf("Graph(restarted): %v", err)
	}
	if len(third.Commits) != len(second.Commits) || third.Commits[0].Hash != head {
		t.Errorf("restarted graph = %+v", third.Commits)
	}
}

func TestGraphCacheDropsRewrittenHistory(t *testing.T) {
	fx := newFixture(t)
	engine := NewEngine(Options{CacheDir: t.TempDir()})
	ctx := t.Context()

	git(t, fx.main, "checkout", "-b", "scratch")
	write(t, filepath.Join(fx.main, "scratch.txt"), "first\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "scratch first")
	oldHead := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))

	if _, err := engine.Graph(ctx, fx.main, 100, 0); err != nil {
		t.Fatalf("Graph(first): %v", err)
	}

	git(t, fx.main, "reset", "--hard", "HEAD~1")
	write(t, filepath.Join(fx.main, "scratch.txt"), "second\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "scratch second")
	newHead := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))

	graph, err := engine.Graph(ctx, fx.main, 100, 0)
	if err != nil {
		t.Fatalf("Graph(rewritten): %v", err)
	}
	found := false
	for _, commit := range graph.Commits {
		if commit.Hash == newHead {
			found = true
		}
		if commit.Hash == oldHead {
			t.Errorf("rewritten commit %s is still in the graph", oldHead)
		}
	}
	if !found {
		t.Errorf("new commit %s is missing from %+v", newHead, graph.Commits)
	}
}

func TestGraphCacheDecorationsFollowRefs(t *testing.T) {
	fx := newFixture(t)
	engine := NewEngine(Options{CacheDir: t.TempDir()})
	ctx := t.Context()

	if _, err := engine.Graph(ctx, fx.main, 100, 0); err != nil {
		t.Fatalf("Graph(first): %v", err)
	}
	git(t, fx.main, "branch", "cache-extra", "feature")

	graph, err := engine.Graph(ctx, fx.main, 100, 0)
	if err != nil {
		t.Fatalf("Graph(second): %v", err)
	}
	found := false
	for _, commit := range graph.Commits {
		for _, ref := range commit.Refs {
			if ref == "cache-extra" {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("cache-extra chip is missing from %+v", graph.Commits)
	}
}
