package gitflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// ErrCommitReferenced means the commit is still reachable from a branch, remote
// branch or tag and cannot be deleted as an orphan.
var ErrCommitReferenced = errors.New("commit is reachable from a branch, remote branch or tag")

// ErrOrphanNotDeletable means no stash entry or keep ref holds the commit, so
// Tachograph has no safe ref to delete.
var ErrOrphanNotDeletable = errors.New("commit is not held by a removable stash or keep ref")

type stashEntry struct {
	Hash     string
	Selector string
	Subject  string
}

// DeleteOrphanCommit removes the refs that keep an orphaned commit alive: a
// stash entry that owns it or a jj keep ref that points directly at it. It
// refuses commits reachable from a branch, remote branch or tag.
func (e *Engine) DeleteOrphanCommit(ctx context.Context, projectPath, hash string) (Result, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return Result{}, err
	}
	if project.MainWorktree == "" {
		return Result{}, fmt.Errorf("%w: project has no checkout", ErrUnknownRepository)
	}
	dir := project.MainWorktree
	fullHash, err := e.resolveRef(ctx, dir, hash)
	if err != nil {
		return Result{}, err
	}
	refs, err := e.refsContaining(ctx, dir, fullHash)
	if err != nil {
		return Result{}, err
	}
	stashMatches, err := e.matchingStashEntries(ctx, dir, fullHash)
	if err != nil {
		return Result{}, err
	}
	if !orphanRefsOnly(refs, fullHash) ||
		(len(stashMatches) == 0 && containsString(refs, "refs/stash")) {
		return Result{}, fmt.Errorf("%w: %s", ErrCommitReferenced, strings.Join(refs, ", "))
	}

	stashCandidates := make(map[string]bool)
	for _, entry := range stashMatches {
		stashCandidates[entry.Hash] = true
		if parents, parentErr := e.commitParents(ctx, dir, entry.Hash); parentErr == nil {
			for _, parent := range parents {
				stashCandidates[parent] = true
			}
		}
	}

	deleted := []string{}
	for _, ref := range removableKeepRefs(refs, fullHash) {
		if _, err := e.run(ctx, dir, "update-ref", "-d", ref, fullHash); err != nil {
			return Result{Output: joinOutput(deleted...)}, fmt.Errorf("delete %s: %w", ref, err)
		}
		deleted = append(deleted, "deleted "+ref)
	}
	dropped := []string{}
	for {
		entries, err := e.matchingStashEntries(ctx, dir, fullHash)
		if err != nil {
			return Result{Output: joinOutput(dropped...)}, err
		}
		if len(entries) == 0 {
			break
		}
		entry := entries[0]
		verified, err := e.read(ctx, dir, "rev-parse", "--verify", "--quiet", entry.Selector+"^{commit}")
		if err != nil || strings.TrimSpace(verified) != entry.Hash {
			return Result{Output: joinOutput(dropped...)}, fmt.Errorf("stash list changed; refresh and retry")
		}
		if _, err := e.run(ctx, dir, "stash", "drop", entry.Selector); err != nil {
			return Result{Output: joinOutput(dropped...)}, fmt.Errorf("drop stash: %w", err)
		}
		dropped = append(dropped, fmt.Sprintf("dropped %s (%s)", entry.Selector, entry.Subject))
	}
	if len(deleted) == 0 && len(dropped) == 0 {
		return Result{}, ErrOrphanNotDeletable
	}
	removed := []string{}
	for candidate := range stashCandidates {
		remaining, refErr := e.refsContaining(ctx, dir, candidate)
		if refErr == nil && len(remaining) == 0 {
			removed = append(removed, candidate)
		}
	}
	if len(deleted) > 0 {
		removed = append(removed, fullHash)
	}
	removed = uniqueStrings(removed)
	e.invalidateGraphCache(ctx, dir)

	return Result{
		State:   "succeeded",
		Output:  joinOutput(append(deleted, dropped...)...),
		Removed: removed,
	}, nil
}

// markDeletableCommits labels stash tips, their direct parents and direct jj
// keep refs that are not reachable from a branch, remote branch or tag. It is a
// read-only probe for the commit detail action.
func (e *Engine) markDeletableCommits(ctx context.Context, dir string, commits []GraphCommit) {
	candidates := make(map[string]bool)
	if entries, err := e.stashEntries(ctx, dir); err == nil {
		for _, entry := range entries {
			candidates[entry.Hash] = true
			parents, err := e.commitParents(ctx, dir, entry.Hash)
			if err != nil {
				continue
			}
			for _, parent := range parents {
				candidates[parent] = true
			}
		}
	}
	for hash := range e.keepRefTips(ctx, dir) {
		candidates[hash] = true
	}
	if len(candidates) == 0 {
		return
	}
	for index := range commits {
		hash := commits[index].Hash
		if !candidates[hash] {
			continue
		}
		refs, err := e.refsContaining(ctx, dir, hash)
		if err != nil {
			continue
		}
		if containsString(refs, "refs/stash") {
			matches, err := e.matchingStashEntries(ctx, dir, hash)
			if err != nil || len(matches) == 0 {
				continue
			}
		}
		commits[index].Deletable = orphanRefsOnly(refs, hash)
	}
}

// keepRefTips maps a commit to the jj keep ref that points directly at it.
func (e *Engine) keepRefTips(ctx context.Context, dir string) map[string]string {
	output, err := e.read(ctx, dir, "for-each-ref", "--format=%(refname)%00%(objectname)", "refs/jj/keep")
	if err != nil {
		return nil
	}
	refs := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.SplitN(strings.TrimSpace(line), "\x00", 2)
		if len(fields) != 2 {
			continue
		}
		refs[strings.TrimSpace(fields[1])] = strings.TrimSpace(fields[0])
	}

	return refs
}

// removableKeepRefs returns the direct keep refs for hash. A keep ref to a
// descendant is deliberately not removable: deleting it would drop more than
// the selected commit.
func removableKeepRefs(refs []string, hash string) []string {
	expected := "refs/jj/keep/" + hash
	removable := []string{}
	for _, ref := range refs {
		if ref == expected {
			removable = append(removable, ref)
		}
	}

	return removable
}

func (e *Engine) stashEntries(ctx context.Context, dir string) ([]stashEntry, error) {
	output, err := e.read(ctx, dir, "stash", "list", "--format=%H%x00%gd%x00%s")
	if err != nil {
		return nil, fmt.Errorf("list stash entries: %w", err)
	}
	entries := []stashEntry{}
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := parseNUL(line, 3)
		if fields == nil {
			continue
		}
		entries = append(entries, stashEntry{
			Hash:     strings.TrimSpace(fields[0]),
			Selector: strings.TrimSpace(fields[1]),
			Subject:  strings.TrimSpace(fields[2]),
		})
	}

	return entries, nil
}

func (e *Engine) matchingStashEntries(ctx context.Context, dir, hash string) ([]stashEntry, error) {
	entries, err := e.stashEntries(ctx, dir)
	if err != nil {
		return nil, err
	}
	matches := []stashEntry{}
	for _, entry := range entries {
		if entry.Hash == hash {
			matches = append(matches, entry)

			continue
		}
		parents, err := e.commitParents(ctx, dir, entry.Hash)
		if err != nil {
			return nil, err
		}
		for _, parent := range parents {
			if parent == hash {
				matches = append(matches, entry)

				break
			}
		}
	}

	return matches, nil
}

// refsContaining returns every ref that contains the commit. Reflog-only
// entries such as older stashes do not appear here; stashEntries covers them.
func (e *Engine) refsContaining(ctx context.Context, dir, hash string) ([]string, error) {
	output, err := e.read(ctx, dir, "for-each-ref", "--contains", hash, "--format=%(refname)")
	if err != nil {
		return nil, fmt.Errorf("list refs containing commit: %w", err)
	}
	refs := []string{}
	for _, line := range strings.Split(output, "\n") {
		ref := strings.TrimSpace(line)
		if ref != "" {
			refs = append(refs, ref)
		}
	}
	sort.Strings(refs)

	return refs, nil
}

// orphanRefsOnly accepts commits referenced solely by refs/stash or by their
// own direct jj keep ref. Older stash entries are reflog-only and produce no
// refs at all; an empty list is accepted because stashEntries decides whether
// such a commit can be dropped.
func orphanRefsOnly(refs []string, hash string) bool {
	keepRef := "refs/jj/keep/" + hash
	for _, ref := range refs {
		if ref == "refs/stash" || ref == keepRef {
			continue
		}

		return false
	}

	return true
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		unique = append(unique, value)
	}
	sort.Strings(unique)

	return unique
}

func (e *Engine) invalidateGraphCache(ctx context.Context, projectPath string) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return
	}
	path := e.cachePath(project.ID)
	if path == "" {
		return
	}
	unlock := e.lockGraph(project.ID)
	defer unlock()
	//nolint:errcheck // cache invalidation is best-effort
	_ = os.Remove(path)
}
