package gitflow

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	graphCacheVersion = 1
	graphCacheFile    = "graph-v1.json"
)

// graphCache is the persisted project graph. Commits stay ordered newest
// first, exactly like git log --topo-order; a refresh only prepends commits
// that appeared after the cached ref tips.
type graphCache struct {
	Version   int               `json:"version"`
	ProjectID string            `json:"projectId"`
	CommonDir string            `json:"commonDir"`
	Refs      []string          `json:"refs"`
	Tags      []string          `json:"tags"`
	Tips      map[string]string `json:"tips"`
	Commits   []GraphCommit     `json:"commits"`
	SavedAt   string            `json:"savedAt,omitempty"`
}

// graphRefs is one read of the project's refs and their commit tips.
type graphRefs struct {
	Refs        []string
	Tags        []string
	Tips        map[string]string
	Decorations map[string][]string
}

// DefaultCacheDir is the per-user graph cache root.
func DefaultCacheDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); dir != "" {
		return filepath.Join(dir, "tachograph", "git"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}

	return filepath.Join(home, ".local", "share", "tachograph", "git"), nil
}

// lockGraph serializes cache use for one project.
func (e *Engine) lockGraph(projectID string) func() {
	e.cacheMu.Lock()
	lock, ok := e.cacheLocks[projectID]
	if !ok {
		lock = &sync.Mutex{}
		e.cacheLocks[projectID] = lock
	}
	e.cacheMu.Unlock()

	lock.Lock()

	return lock.Unlock
}

func (e *Engine) cachePath(projectID string) string {
	if e.cacheDir == "" || projectID == "" {
		return ""
	}

	return filepath.Join(e.cacheDir, projectID+"-"+graphCacheFile)
}

func (e *Engine) loadGraphCache(projectID, commonDir string) *graphCache {
	path := e.cachePath(projectID)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cache graphCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil
	}
	if cache.Version != graphCacheVersion || cache.ProjectID != projectID || cache.CommonDir != commonDir {
		return nil
	}
	if cache.Tips == nil {
		cache.Tips = map[string]string{}
	}

	return &cache
}

func (e *Engine) saveGraphCache(cache *graphCache) {
	path := e.cachePath(cache.ProjectID)
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	cache.Version = graphCacheVersion
	cache.SavedAt = time.Now().UTC().Format(time.RFC3339)
	data, err := json.Marshal(cache)
	if err != nil {
		return
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return
	}
	//nolint:errcheck // the graph cache is best-effort
	_ = os.Rename(temporary, path)
}

// graphRefTip reads every ref with the commit it points at. Branches, remotes
// and tags are decorated; other refs (stash, jj keep refs, notes, ...) still
// participate in cache invalidation because --all shows their commits.
func (e *Engine) graphRefTip(ctx context.Context, dir string) (graphRefs, error) {
	output, err := e.read(ctx, dir, "for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(*objectname)%00%(symref)")
	if err != nil {
		return graphRefs{}, fmt.Errorf("list refs: %w", err)
	}
	refs := []string{}
	tags := []string{}
	tips := make(map[string]string)
	decorations := make(map[string][]string)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := parseNUL(line, 4)
		if fields == nil || fields[3] != "" {
			continue
		}
		commit := strings.TrimSpace(fields[2])
		if commit == "" {
			commit = strings.TrimSpace(fields[1])
		}
		if commit == "" {
			continue
		}
		full := fields[0]
		short := ""
		switch {
		case strings.HasPrefix(full, "refs/heads/"):
			short = strings.TrimPrefix(full, "refs/heads/")
		case strings.HasPrefix(full, "refs/remotes/"):
			short = strings.TrimPrefix(full, "refs/remotes/")
		case strings.HasPrefix(full, "refs/tags/"):
			short = strings.TrimPrefix(full, "refs/tags/")
			tags = append(tags, short)
		default:
			// Hidden refs keep commits alive for --all (stash, jj keep refs,
			// notes, ...). Track their tips for cache invalidation without
			// turning them into branch chips.
			tips[full] = commit

			continue
		}
		tips[full] = commit
		refs = append(refs, short)
		decorations[commit] = append(decorations[commit], short)
	}

	sortTags(tags)
	if _, code, err := e.runStatus(ctx, dir, "symbolic-ref", "-q", "HEAD"); err == nil && code != 0 {
		head, err := e.read(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
		if err == nil && strings.TrimSpace(head) != "" {
			tips["HEAD"] = strings.TrimSpace(head)
		}
	}

	return graphRefs{Refs: refs, Tags: tags, Tips: tips, Decorations: decorations}, nil
}

// graphCacheUsable reports whether the cached order still covers every current
// tip. A ref that moved backwards, disappeared or was rewritten forces a full
// rebuild so unreachable commits never linger in the graph.
func (e *Engine) graphCacheUsable(ctx context.Context, dir string, cache *graphCache, tips map[string]string) bool {
	if cache == nil || len(cache.Commits) == 0 {
		return false
	}
	for ref, oldHash := range cache.Tips {
		newHash, ok := tips[ref]
		if !ok {
			return false
		}
		if oldHash == newHash {
			continue
		}
		if !e.isAncestor(ctx, dir, oldHash, newHash) {
			return false
		}
	}
	for ref := range tips {
		if _, ok := cache.Tips[ref]; !ok {
			return false
		}
	}

	return true
}

func (e *Engine) isAncestor(ctx context.Context, dir, ancestor, descendant string) bool {
	_, code, err := e.runStatus(ctx, dir, "merge-base", "--is-ancestor", ancestor, descendant)

	return err == nil && code == 0
}

// graphLog reads commits reachable from all refs but not from the excluded
// tips. Excluding the cached tips is what makes a refresh incremental.
func (e *Engine) graphLog(ctx context.Context, dir string, exclude []string) ([]GraphCommit, error) {
	args := []string{"log", "--all", "--topo-order", "--format=" + graphFormat}
	for _, hash := range exclude {
		if strings.TrimSpace(hash) != "" {
			args = append(args, "^"+hash)
		}
	}
	output, err := e.read(ctx, dir, args...)
	if err != nil {
		return nil, fmt.Errorf("read commit graph: %w", err)
	}

	commits := make([]GraphCommit, 0, 256)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := parseNUL(line, 8)
		if fields == nil {
			continue
		}
		commit := GraphCommit{
			Hash:    fields[0],
			Parents: strings.Fields(fields[1]),
			Time:    fields[2],
			Author:  fields[3],
			Refs:    decorationRefs(fields[4]),
			Subject: fields[5],
		}
		commit.Signature, commit.Signer = normalizeSignature(fields[6], fields[7])
		if commit.Parents == nil {
			commit.Parents = []string{}
		}
		commits = append(commits, commit)
	}
	markUnverifiedSignatures(ctx, e, dir, commits)

	return commits, nil
}

// refreshGraph returns the ordered commit list, loading either the whole
// history or only the commits after the cached tips.
func (e *Engine) refreshGraph(ctx context.Context, project ProjectRef, refs graphRefs) ([]GraphCommit, error) {
	cache := e.loadGraphCache(project.ID, project.CommonDir)
	if !e.graphCacheUsable(ctx, project.MainWorktree, cache, refs.Tips) {
		commits, err := e.graphLog(ctx, project.MainWorktree, nil)
		if err != nil {
			return nil, err
		}
		e.saveGraphCache(&graphCache{
			ProjectID: project.ID,
			CommonDir: project.CommonDir,
			Refs:      refs.Refs,
			Tags:      refs.Tags,
			Tips:      refs.Tips,
			Commits:   commits,
		})

		return commits, nil
	}

	if sameTips(cache.Tips, refs.Tips) {
		return cache.Commits, nil
	}

	fresh, err := e.graphLog(ctx, project.MainWorktree, distinctTips(cache.Tips))
	if err != nil {
		return nil, err
	}
	if len(fresh) == 0 {
		cache.Refs = refs.Refs
		cache.Tags = refs.Tags
		cache.Tips = refs.Tips
		e.saveGraphCache(cache)

		return cache.Commits, nil
	}

	known := make(map[string]bool, len(cache.Commits))
	for _, commit := range cache.Commits {
		known[commit.Hash] = true
	}
	added := make([]GraphCommit, 0, len(fresh))
	for _, commit := range fresh {
		if known[commit.Hash] {
			continue
		}
		added = append(added, commit)
	}
	commits := append(added, cache.Commits...)
	cache.Refs = refs.Refs
	cache.Tags = refs.Tags
	cache.Tips = refs.Tips
	cache.Commits = commits
	e.saveGraphCache(cache)

	return commits, nil
}

func sameTips(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}

	return true
}

func distinctTips(tips map[string]string) []string {
	seen := make(map[string]bool, len(tips))
	values := make([]string, 0, len(tips))
	for _, hash := range tips {
		if seen[hash] {
			continue
		}
		seen[hash] = true
		values = append(values, hash)
	}
	sort.Strings(values)

	return values
}
