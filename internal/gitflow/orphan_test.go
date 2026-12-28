package gitflow

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteOrphanStashCommit(t *testing.T) {
	repo := orphanRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})

	git(t, repo, "stash", "push", "-q", "-m", "work in progress")
	entries := strings.Fields(strings.TrimSpace(git(t, repo, "stash", "list", "--format=%H")))
	if len(entries) != 1 {
		t.Fatalf("stash entries = %v, want one", entries)
	}
	stashHash := entries[0]
	parents := strings.Fields(strings.TrimSpace(git(t, repo, "rev-list", "--parents", "-n", "1", stashHash)))
	if len(parents) < 3 {
		t.Fatalf("stash parents = %v, want HEAD and index", parents)
	}
	indexHash := parents[2]

	graph, err := engine.Graph(ctx, repo, 100, 0)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	for _, commit := range graph.Commits {
		switch commit.Hash {
		case stashHash, indexHash:
			if !commit.Deletable {
				t.Errorf("commit %s is not marked deletable: %+v", commit.Hash, commit)
			}
		}
	}

	result, err := engine.DeleteOrphanCommit(ctx, repo, indexHash)
	if err != nil {
		t.Fatalf("DeleteOrphanCommit(index): %v", err)
	}
	if !strings.Contains(result.Output, "dropped stash@{0}") {
		t.Errorf("output = %q", result.Output)
	}
	if !containsString(result.Removed, stashHash) || !containsString(result.Removed, indexHash) {
		t.Errorf("removed = %v, want stash and index commit", result.Removed)
	}
	if list := strings.TrimSpace(git(t, repo, "stash", "list")); list != "" {
		t.Errorf("stash list after delete = %q", list)
	}

	graph, err = engine.Graph(ctx, repo, 100, 0)
	if err != nil {
		t.Fatalf("Graph after delete: %v", err)
	}
	for _, commit := range graph.Commits {
		if commit.Hash == stashHash || commit.Hash == indexHash {
			t.Errorf("stash commit %s still in graph", commit.Hash)
		}
	}
}

func TestDeleteOrphanRefusesReferencedAndUnknownCommits(t *testing.T) {
	repo := orphanRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})

	head := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))
	if _, err := engine.DeleteOrphanCommit(ctx, repo, head); !errors.Is(err, ErrCommitReferenced) {
		t.Errorf("DeleteOrphanCommit(HEAD) error = %v, want ErrCommitReferenced", err)
	}

	tree := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD^{tree}"))
	dangling := strings.TrimSpace(git(t, repo, "commit-tree", tree, "-p", "HEAD", "-m", "dangling"))
	if _, err := engine.DeleteOrphanCommit(ctx, repo, dangling); !errors.Is(err, ErrOrphanNotDeletable) {
		t.Errorf("DeleteOrphanCommit(dangling) error = %v, want ErrOrphanNotDeletable", err)
	}
	if _, err := engine.DeleteOrphanCommit(ctx, repo, "deadbeef"); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("DeleteOrphanCommit(unknown) error = %v, want ErrUnknownRef", err)
	}
}

func TestDeleteOrphanKeepRefCommit(t *testing.T) {
	repo := orphanRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})

	tree := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD^{tree}"))
	orphan := strings.TrimSpace(git(t, repo, "commit-tree", tree, "-p", "HEAD", "-m", ""))
	ref := "refs/jj/keep/" + orphan
	git(t, repo, "update-ref", ref, orphan)

	graph, err := engine.Graph(ctx, repo, 100, 0)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	found := false
	for _, commit := range graph.Commits {
		if commit.Hash == orphan {
			found = true
			if !commit.Deletable {
				t.Errorf("keep-ref commit is not marked deletable: %+v", commit)
			}
		}
	}
	if !found {
		t.Fatalf("keep-ref commit %s missing from graph", orphan)
	}

	result, err := engine.DeleteOrphanCommit(ctx, repo, orphan)
	if err != nil {
		t.Fatalf("DeleteOrphanCommit: %v", err)
	}
	if !strings.Contains(result.Output, "deleted "+ref) {
		t.Errorf("output = %q", result.Output)
	}
	if !containsString(result.Removed, orphan) {
		t.Errorf("removed = %v, want %s", result.Removed, orphan)
	}
	if _, code, err := engine.runStatus(ctx, repo, "show-ref", "--verify", "--quiet", ref); err != nil || code == 0 {
		t.Errorf("keep ref still exists: code=%d err=%v", code, err)
	}
}

func TestDeleteOrphanKeepRefRefusesAncestorsOfKeptCommits(t *testing.T) {
	repo := orphanRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})

	tree := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD^{tree}"))
	parent := strings.TrimSpace(git(t, repo, "commit-tree", tree, "-p", "HEAD", "-m", "parent"))
	child := strings.TrimSpace(git(t, repo, "commit-tree", tree, "-p", parent, "-m", "child"))
	git(t, repo, "update-ref", "refs/jj/keep/"+child, child)

	if _, err := engine.DeleteOrphanCommit(ctx, repo, parent); !errors.Is(err, ErrCommitReferenced) {
		t.Errorf("DeleteOrphanCommit(ancestor) error = %v, want ErrCommitReferenced", err)
	}
	if _, err := engine.DeleteOrphanCommit(ctx, repo, child); err != nil {
		t.Errorf("DeleteOrphanCommit(child): %v", err)
	}
}

func TestGraphCacheRefreshesAfterStashDrop(t *testing.T) {
	repo := orphanRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{CacheDir: t.TempDir()})

	git(t, repo, "stash", "push", "-q", "-m", "cached work")
	stashHash := strings.Fields(strings.TrimSpace(git(t, repo, "stash", "list", "--format=%H")))[0]

	graph, err := engine.Graph(ctx, repo, 100, 0)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	if !graphHasCommit(graph, stashHash) {
		t.Fatalf("stash commit %s missing from the first graph", stashHash)
	}
	if _, err := engine.DeleteOrphanCommit(ctx, repo, stashHash); err != nil {
		t.Fatalf("DeleteOrphanCommit: %v", err)
	}

	graph, err = engine.Graph(ctx, repo, 100, 0)
	if err != nil {
		t.Fatalf("Graph after delete: %v", err)
	}
	if graphHasCommit(graph, stashHash) {
		t.Errorf("dropped stash commit %s is still in the cached graph", stashHash)
	}
}

func graphHasCommit(graph Graph, hash string) bool {
	for _, commit := range graph.Commits {
		if commit.Hash == hash {
			return true
		}
	}

	return false
}

func orphanRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	git(t, repo, "config", "commit.gpgsign", "false")
	write(t, filepath.Join(repo, "a.txt"), "base\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")
	write(t, filepath.Join(repo, "a.txt"), "changed\n")

	return repo
}
