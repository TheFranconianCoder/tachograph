package gitflow

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// DivergedError reports a pull that cannot fast-forward because both sides
// advanced. It matches ErrDiverged.
type DivergedError struct {
	Ahead  int
	Behind int
}

func (e *DivergedError) Error() string {
	return fmt.Sprintf("%s: %d ahead, %d behind; resolve it in a terminal (fetch, then merge or rebase)",
		ErrDiverged, e.Ahead, e.Behind)
}

func (e *DivergedError) Is(target error) bool {
	return target == ErrDiverged
}

// Fetch updates every remote-tracking ref. Pruning is explicit so the caller
// can disable it; the result lists refs that disappeared.
func (e *Engine) Fetch(ctx context.Context, worktreePath string, prune bool) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	remotes, err := e.remotes(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if len(remotes) == 0 {
		return Result{}, ErrNoRemotes
	}

	var before map[string]string
	if prune {
		before, _ = e.remoteTrackingRefs(ctx, dir)
	}
	args := []string{"fetch", "--all"}
	if prune {
		args = append(args, "--prune")
	}
	output, err := e.runCombined(ctx, dir, args...)
	if err != nil {
		return Result{Output: output}, fmt.Errorf("fetch: %w", err)
	}

	removed := []string{}
	if prune && before != nil {
		if after, afterErr := e.remoteTrackingRefs(ctx, dir); afterErr == nil {
			for ref := range before {
				if _, ok := after[ref]; !ok {
					removed = append(removed, ref)
				}
			}
			sort.Strings(removed)
		}
	}

	summary := fmt.Sprintf("fetched %d %s", len(remotes), plural(len(remotes), "remote", "remotes"))
	if len(removed) > 0 {
		summary += fmt.Sprintf(", removed %d stale %s", len(removed), plural(len(removed), "ref", "refs"))
	}
	return Result{
		State:       "succeeded",
		Output:      joinOutput(summary, output),
		RemovedRefs: removed,
	}, nil
}

// Pull fetches the branch's upstream and fast-forwards it. It never merges an
// upstream that diverged and never rebases.
func (e *Engine) Pull(ctx context.Context, worktreePath, strategy string) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if strategy == "" {
		strategy = "ff-only"
	}
	if strategy != "ff-only" {
		return Result{}, fmt.Errorf("%w: only the ff-only pull strategy is supported", ErrInvalidInput)
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	branch, err := e.currentBranch(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	clean, err := e.targetClean(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if !clean {
		return Result{Branch: branch, State: "dirty"}, ErrWorktreeDirty
	}
	upstream, err := e.upstreamName(ctx, dir)
	if err != nil {
		return Result{Branch: branch}, err
	}
	if upstream == "" {
		return Result{Branch: branch, State: "no-upstream"}, ErrNoUpstream
	}
	remote, err := e.branchRemote(ctx, dir, branch, upstream)
	if err != nil {
		return Result{Branch: branch, Upstream: upstream}, err
	}
	remotes, err := e.remotes(ctx, dir)
	if err != nil {
		return Result{Branch: branch, Upstream: upstream}, err
	}
	if remote == "" || remote == "." {
		return Result{Branch: branch, Upstream: upstream, State: "no-upstream"}, ErrNoUpstream
	}
	if !validRemoteName(remote) || !containsString(remotes, remote) {
		return Result{Branch: branch, Upstream: upstream}, fmt.Errorf("%w: %s", ErrUnknownRemote, remote)
	}

	result := Result{State: "up-to-date", Branch: branch, Upstream: upstream}
	output, err := e.runCombined(ctx, dir, "fetch", remote, "--prune")
	if err != nil {
		result.Output = output
		return result, fmt.Errorf("fetch before pull: %w", err)
	}
	upstreamHash, err := e.upstreamCommit(ctx, dir)
	if err != nil {
		result.Output = output
		return result, err
	}
	ahead, behind, err := e.aheadBehind(ctx, dir, "HEAD", upstreamHash)
	if err != nil {
		result.Output = output
		return result, err
	}
	result.Ahead = ahead
	result.Behind = behind
	result.Output = joinOutput(pullSummary(branch, upstream, ahead, behind), output)
	if behind == 0 {
		return result, nil
	}
	if ahead > 0 {
		result.State = "diverged"
		return result, &DivergedError{Ahead: ahead, Behind: behind}
	}

	mergeOutput, err := e.runCombined(ctx, dir, "merge", "--ff-only", upstreamHash)
	if err != nil {
		result.State = "failed"
		result.Output = joinOutput(result.Output, mergeOutput)
		return result, fmt.Errorf("fast-forward pull: %w", err)
	}
	head, err := e.headCommit(ctx, dir)
	if err != nil {
		result.State = "failed"
		return result, err
	}
	result.State = "fast-forward"
	result.Commit = head
	result.Ahead = 0
	result.Behind = 0
	result.Output = joinOutput(result.Output, mergeOutput)
	return result, nil
}

// Push publishes or updates the branch on its upstream remote. It never
// force-pushes and never deletes a remote branch.
func (e *Engine) Push(ctx context.Context, worktreePath string, publish bool, remote string) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	branch, err := e.currentBranch(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	upstream, err := e.upstreamName(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	remotes, err := e.remotes(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if len(remotes) == 0 {
		return Result{Branch: branch}, ErrNoRemotes
	}

	result := Result{State: "succeeded", Branch: branch, Upstream: upstream}
	configuredRemote, err := e.branchRemote(ctx, dir, branch, upstream)
	if err != nil {
		return result, err
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		remote = configuredRemote
	}
	if remote == "" || remote == "." {
		switch {
		case containsString(remotes, "origin"):
			remote = "origin"
		case len(remotes) == 1:
			remote = remotes[0]
		}
	}
	if remote == "" {
		return result, fmt.Errorf("%w: choose a remote", ErrUnknownRemote)
	}
	if !validRemoteName(remote) || !containsString(remotes, remote) {
		return result, fmt.Errorf("%w: %s", ErrUnknownRemote, remote)
	}
	if !publish && upstream == "" {
		result.State = "no-upstream"
		return result, ErrNoUpstream
	}

	targetRef := "refs/heads/" + branch
	if !publish {
		targetRef, err = e.branchMergeRef(ctx, dir, branch, upstream)
		if err != nil {
			return result, err
		}
	}
	if upstream != "" {
		if upstreamHash, hashErr := e.upstreamCommit(ctx, dir); hashErr == nil {
			if ahead, behind, countErr := e.aheadBehind(ctx, dir, "HEAD", upstreamHash); countErr == nil {
				result.Ahead = ahead
				result.Behind = behind
			}
		}
	}

	args := []string{"push"}
	if publish {
		args = append(args, "-u")
	}
	args = append(args, remote, "HEAD:"+targetRef)
	output, err := e.runCombined(ctx, dir, args...)
	result.Output = output
	if err != nil {
		switch {
		case isPushRejected(output):
			result.State = "rejected"
			return result, fmt.Errorf("%w: fetch and integrate the remote changes in a terminal; Tachograph never force-pushes", ErrPushRejected)
		case isPushHookRejected(output):
			result.State = "rejected"
			return result, fmt.Errorf("%w: inspect the hook output or run the same command in tachograph shell; Tachograph never bypasses Git hooks", ErrPushHookRejected)
		case isAuthFailure(output):
			result.State = "failed"
			return result, fmt.Errorf("%w: run the same command in tachograph shell or a terminal", ErrAuthRequired)
		default:
			result.State = "failed"
			return result, fmt.Errorf("push: %w", err)
		}
	}

	head, err := e.headCommit(ctx, dir)
	if err != nil {
		return result, err
	}
	if publish {
		if updated, upstreamErr := e.upstreamName(ctx, dir); upstreamErr == nil && updated != "" {
			result.Upstream = updated
		}
	}
	result.Commit = head
	result.Ahead = 0
	result.Behind = 0
	result.Output = joinOutput(pushSummary(branch, remote, output), output)
	return result, nil
}

// runCombined returns stdout and stderr together. Network commands report their
// progress on stderr, so the operation log needs both streams.
func (e *Engine) runCombined(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := e.context(ctx)
	defer cancel()
	stdout, stderr, err := e.raw(ctx, dir, args...)
	output := normalizeSyncOutput(stdout, stderr)
	if err != nil {
		if output == "" {
			output = err.Error()
		}
		return output, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return output, nil
}

func normalizeSyncOutput(stdout, stderr string) string {
	combined := stdout
	if strings.TrimSpace(stderr) != "" {
		if strings.TrimSpace(combined) != "" {
			combined += "\n"
		}
		combined += stderr
	}
	combined = strings.ReplaceAll(combined, "\r\n", "\n")
	combined = strings.ReplaceAll(combined, "\r", "\n")
	lines := strings.Split(combined, "\n")
	kept := lines[:0]
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func joinOutput(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			kept = append(kept, strings.TrimSpace(part))
		}
	}
	return strings.Join(kept, "\n")
}

func pullSummary(branch, upstream string, ahead, behind int) string {
	switch {
	case ahead == 0 && behind == 0:
		return fmt.Sprintf("%s is up to date with %s", branch, upstream)
	case behind == 0:
		return fmt.Sprintf("%s is %d %s ahead of %s", branch, ahead, plural(ahead, "commit", "commits"), upstream)
	case ahead == 0:
		return fmt.Sprintf("%s is %d %s behind %s", branch, behind, plural(behind, "commit", "commits"), upstream)
	default:
		return fmt.Sprintf("%s has diverged from %s: %d ahead, %d behind", branch, upstream, ahead, behind)
	}
}

func pushSummary(branch, remote, output string) string {
	if strings.Contains(strings.ToLower(output), "everything up-to-date") {
		return fmt.Sprintf("everything up to date with %s", remote)
	}
	return fmt.Sprintf("pushed %s to %s", branch, remote)
}

func isPushRejected(output string) bool {
	lower := strings.ToLower(output)
	for _, marker := range []string{
		"non-fast-forward",
		"fetch first",
		"[rejected]",
		"[remote rejected]",
		"updates were rejected",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// isPushHookRejected recognizes a hook failure. Git prints "failed to push some
// refs" for a rejected update and for a hook that exits non-zero, so the test
// also requires the hook banner. Remote rejections are classified first by
// isPushRejected.
func isPushHookRejected(output string) bool {
	if isPushRejected(output) {
		return false
	}
	lower := strings.ToLower(output)
	if !strings.Contains(lower, "failed to push some refs") {
		return false
	}
	for _, marker := range []string{
		"pre-push",
		"lefthook",
		"hook declined",
		"hook was declined",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isAuthFailure(output string) bool {
	lower := strings.ToLower(output)
	for _, marker := range []string{
		"authentication failed",
		"could not read username",
		"could not read password",
		"terminal prompts disabled",
		"permission denied (publickey)",
		"access denied",
		"no such identity",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func (e *Engine) currentBranch(ctx context.Context, dir string) (string, error) {
	output, code, err := e.runStatus(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || code != 0 || strings.TrimSpace(output) == "" {
		return "", ErrDetachedHead
	}
	return strings.TrimSpace(output), nil
}

// upstreamName returns the configured upstream in short form. A missing
// upstream is not an error: the callers decide whether it is allowed.
func (e *Engine) upstreamName(ctx context.Context, dir string) (string, error) {
	output, err := e.read(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(output), nil
}

func (e *Engine) upstreamCommit(ctx context.Context, dir string) (string, error) {
	output, err := e.read(ctx, dir, "rev-parse", "--verify", "--quiet", "@{upstream}^{commit}")
	if err != nil || strings.TrimSpace(output) == "" {
		return "", ErrNoUpstream
	}
	return strings.TrimSpace(output), nil
}

func (e *Engine) branchRemote(ctx context.Context, dir, branch, upstream string) (string, error) {
	remote, err := e.read(ctx, dir, "config", "--get", "branch."+branch+".remote")
	if err != nil {
		remote = ""
	}
	remote = strings.TrimSpace(remote)
	if remote != "" && remote != "." {
		return remote, nil
	}
	if index := strings.Index(upstream, "/"); index > 0 {
		return upstream[:index], nil
	}
	return "", nil
}

func (e *Engine) branchMergeRef(ctx context.Context, dir, branch, upstream string) (string, error) {
	merge, err := e.read(ctx, dir, "config", "--get", "branch."+branch+".merge")
	if err != nil {
		merge = ""
	}
	merge = strings.TrimSpace(merge)
	if merge != "" {
		if !strings.HasPrefix(merge, "refs/") {
			merge = "refs/heads/" + merge
		}
		return merge, nil
	}
	if index := strings.Index(upstream, "/"); index >= 0 && index+1 < len(upstream) {
		return "refs/heads/" + upstream[index+1:], nil
	}
	return "refs/heads/" + branch, nil
}

func (e *Engine) aheadBehind(ctx context.Context, dir, local, remote string) (int, int, error) {
	output, err := e.read(ctx, dir, "rev-list", "--left-right", "--count", local+"..."+remote)
	if err != nil {
		return 0, 0, fmt.Errorf("compare with upstream: %w", err)
	}
	fields := strings.Fields(output)
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("compare with upstream: unexpected output %q", output)
	}
	return parseInt(fields[0]), parseInt(fields[1]), nil
}

func (e *Engine) remoteTrackingRefs(ctx context.Context, dir string) (map[string]string, error) {
	output, err := e.read(ctx, dir, "for-each-ref", "--format=%(refname:short)%00%(objectname)", "refs/remotes")
	if err != nil {
		return nil, err
	}
	refs := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.SplitN(line, "\x00", 2)
		if len(fields) != 2 {
			continue
		}
		refs[fields[0]] = fields[1]
	}
	return refs, nil
}

func validRemoteName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && !strings.HasPrefix(name, "-") &&
		!strings.ContainsAny(name, " \t\r\n\x00") && !hasControl(name)
}

func containsString(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

var _ error = (*DivergedError)(nil)
