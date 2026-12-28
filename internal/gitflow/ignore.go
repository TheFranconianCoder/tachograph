package gitflow

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// IgnoreOption is one ready-to-write .gitignore pattern for an untracked file.
type IgnoreOption struct {
	Pattern string `json:"pattern"`
	Label   string `json:"label"`
	Hint    string `json:"hint,omitempty"`
}

// IgnorePreview lists the patterns the UI can choose for one untracked file.
type IgnorePreview struct {
	File     string         `json:"file"`
	Patterns []IgnoreOption `json:"patterns"`
}

// IgnorePreview builds the pattern choices for an untracked file. The file must
// still be part of the change set; an already ignored file never appears there.
func (e *Engine) IgnorePreview(ctx context.Context, worktreePath, file string) (IgnorePreview, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return IgnorePreview{}, err
	}
	cleaned, ok := cleanFilePath(file)
	if !ok {
		return IgnorePreview{}, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
	}
	if err := e.requireUntracked(ctx, dir, cleaned); err != nil {
		return IgnorePreview{}, err
	}

	return IgnorePreview{File: cleaned, Patterns: ignoreOptions(cleaned)}, nil
}

// Ignore appends one of the previewed patterns to the worktree's root
// .gitignore. The file stays on disk and leaves the change list once Git reads
// the new entry.
func (e *Engine) Ignore(ctx context.Context, worktreePath, file, pattern string) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	cleaned, ok := cleanFilePath(file)
	if !ok {
		return Result{}, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
	}
	if err := e.requireUntracked(ctx, dir, cleaned); err != nil {
		return Result{}, err
	}
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || hasControl(pattern) {
		return Result{}, fmt.Errorf("%w: invalid ignore pattern", ErrInvalidInput)
	}
	valid := false
	for _, option := range ignoreOptions(cleaned) {
		if option.Pattern == pattern {
			valid = true

			break
		}
	}
	if !valid {
		return Result{}, fmt.Errorf("%w: unsupported ignore pattern", ErrInvalidInput)
	}

	gitignorePath := filepath.Join(dir, ".gitignore")
	mode := os.FileMode(0o644)
	if info, statErr := os.Lstat(gitignorePath); statErr == nil {
		if !info.Mode().IsRegular() {
			return Result{}, fmt.Errorf("%w: .gitignore is not a regular file", ErrInvalidInput)
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(statErr) {
		return Result{}, fmt.Errorf("read .gitignore: %w", statErr)
	}

	existing, err := os.ReadFile(gitignorePath)
	if err != nil && !os.IsNotExist(err) {
		return Result{}, fmt.Errorf("read .gitignore: %w", err)
	}
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == pattern {
			return Result{
				State:  "succeeded",
				Output: fmt.Sprintf("%s is already ignored by %s", cleaned, pattern),
			}, nil
		}
	}
	content := string(existing)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += pattern + "\n"
	if err := os.WriteFile(gitignorePath, []byte(content), mode); err != nil {
		return Result{}, fmt.Errorf("write .gitignore: %w", err)
	}

	return Result{
		State:  "succeeded",
		Output: fmt.Sprintf("ignored %s with %s", cleaned, pattern),
	}, nil
}

func (e *Engine) requireUntracked(ctx context.Context, dir, file string) error {
	changes, err := e.Changes(ctx, dir)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if change.Path != file {
			continue
		}
		if !change.Untracked {
			return fmt.Errorf("%w: %s is tracked", ErrNotIgnorable, file)
		}

		return nil
	}

	return fmt.Errorf("%w: %s is not an untracked change", ErrNotIgnorable, file)
}

// ignoreOptions derives anchored, filename, directory and extension patterns
// from a repository-relative file path. Duplicate patterns are removed.
func ignoreOptions(file string) []IgnoreOption {
	dir, base := path.Split(file)
	dir = strings.TrimSuffix(dir, "/")
	options := make([]IgnoreOption, 0, 6)
	seen := make(map[string]bool, 6)
	add := func(pattern, label, hint string) {
		if pattern == "" || seen[pattern] {
			return
		}
		seen[pattern] = true
		options = append(options, IgnoreOption{Pattern: pattern, Label: label, Hint: hint})
	}

	add("/"+file, "Absolute path", "Anchors the exact file at the repository root.")
	add(base, "File name only", "Matches a file with this name in any directory.")
	if dir != "" {
		add("/"+dir+"/", "Directory only", "Ignores everything below this directory.")
	}
	if extension := path.Ext(base); extension != "" && extension != "." {
		if dir != "" {
			add("/"+dir+"/*"+extension, "Extension in this directory", "Matches files with this extension in this directory.")
		} else {
			add("/*"+extension, "Extension at the root", "Matches files with this extension at the repository root.")
		}
		add("*"+extension, "Extension anywhere", "Matches files with this extension anywhere in the repository.")
	}
	if dir != "" {
		add(path.Base(dir)+"/", "Directory name anywhere", "Matches any directory with this name.")
	}

	return options
}
