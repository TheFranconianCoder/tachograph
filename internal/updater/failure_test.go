package updater

import (
	"strings"
	"testing"
)

func TestCompactProblemCollapsesRateLimit(t *testing.T) {
	got := compactProblem("GitHub API 403 Forbidden: rate limit exceeded\n" + strings.Repeat("noise\n", 100))
	if got != "GitHub API rate limit reached. Sign in with `gh auth login` or set GITHUB_TOKEN, then retry." {
		t.Fatalf("got %q", got)
	}
}

func TestCompactProblemCapsLongText(t *testing.T) {
	got := compactProblem(strings.Repeat("word ", 300))
	if len([]rune(got)) > maxProblemChars {
		t.Fatalf("problem not capped: %d runes", len([]rune(got)))
	}
	if strings.Contains(got, "\n") {
		t.Fatalf("newlines not collapsed: %q", got)
	}
}
