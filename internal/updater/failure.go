package updater

import (
	"regexp"
	"strings"
)

const maxProblemChars = 320

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// compactProblem keeps persisted and displayed update check errors short. Raw
// command output can be very long and would otherwise dominate the UI.
func compactProblem(text string) string {
	text = strings.TrimSpace(ansiPattern.ReplaceAllString(text, ""))
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "too many requests") ||
		(strings.Contains(lower, "403") && strings.Contains(lower, "forbidden")) {
		if strings.Contains(lower, "github") || strings.Contains(lower, "api.github") {
			return "GitHub API rate limit reached. Sign in with `gh auth login` or set GITHUB_TOKEN, then retry."
		}

		return "Rate limit reached. Retry later."
	}
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= maxProblemChars {
		return text
	}

	return strings.TrimSpace(string(runes[:maxProblemChars-1])) + "…"
}
