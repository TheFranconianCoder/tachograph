package gitflow

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var commitHashPattern = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

// validateRefName rejects anything that could be read as a Git option or a
// revision expression. A resolved ref must still pass rev-parse afterwards.
func validateRefName(ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return fmt.Errorf("%w: empty ref", ErrUnknownRef)
	}
	if strings.HasPrefix(ref, "-") {
		return fmt.Errorf("%w: %s", ErrUnknownRef, ref)
	}
	if strings.ContainsAny(ref, " \t\r\n\x00") || hasControl(ref) {
		return fmt.Errorf("%w: %s", ErrUnknownRef, ref)
	}
	for _, forbidden := range []string{"..", "@{", "\\", "//", "~", "^", ":", "?", "*", "[", "]", " "} {
		if strings.Contains(ref, forbidden) {
			return fmt.Errorf("%w: %s", ErrUnknownRef, ref)
		}
	}
	if strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".") {
		return fmt.Errorf("%w: %s", ErrUnknownRef, ref)
	}

	return nil
}

func hasControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}

	return false
}

// resolveRef turns a branch, remote-tracking ref, tag or commit hash into a
// full commit hash. Anything that does not resolve is ErrUnknownRef.
func (e *Engine) resolveRef(ctx context.Context, dir, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if err := validateRefName(ref); err != nil {
		return "", err
	}
	if !commitHashPattern.MatchString(ref) {
		// Accept only names Git reports as refs, not arbitrary revision
		// expressions such as "main~3" or "HEAD@{1}".
		if !e.refExists(ctx, dir, ref) {
			return "", fmt.Errorf("%w: %s", ErrUnknownRef, ref)
		}
	}
	output, err := e.read(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil || strings.TrimSpace(output) == "" {
		return "", fmt.Errorf("%w: %s", ErrUnknownRef, ref)
	}

	return strings.TrimSpace(output), nil
}

// refExists reports whether ref is a known local branch, remote-tracking branch
// or tag.
func (e *Engine) refExists(ctx context.Context, dir, ref string) bool {
	for _, prefix := range []string{"refs/heads/", "refs/remotes/", "refs/tags/"} {
		if output, err := e.read(ctx, dir, "rev-parse", "--verify", "--quiet", prefix+ref); err == nil && strings.TrimSpace(output) != "" {
			return true
		}
	}

	return false
}

// cleanFilePath validates a repository-relative path used as a pathspec.
func cleanFilePath(value string) (string, bool) {
	cleaned := filepath.Clean(strings.TrimSpace(value))
	if cleaned == "" || cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) {
		return "", false
	}
	if strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", false
	}
	if strings.HasPrefix(cleaned, "-") || hasControl(cleaned) {
		return "", false
	}

	return filepath.ToSlash(cleaned), true
}

// cleanFiles validates and deduplicates a file selection.
func cleanFiles(values []string) ([]string, error) {
	seen := make(map[string]bool, len(values))
	files := make([]string, 0, len(values))
	for _, value := range values {
		cleaned, ok := cleanFilePath(value)
		if !ok {
			return nil, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
		}
		if seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		files = append(files, cleaned)
	}

	return files, nil
}
