package gitflow

import "testing"

func TestSanitizeRemoteURL(t *testing.T) {
	cases := map[string]string{
		"https://user:token@github.com/owner/repo.git":      "https://github.com/owner/repo.git",
		"https://token@dev.azure.com/org/project/_git/repo": "https://dev.azure.com/org/project/_git/repo",
		"ssh://git@github.com/owner/repo.git":               "ssh://git@github.com/owner/repo.git",
		"git@github.com:owner/repo.git":                     "git@github.com:owner/repo.git",
		"/tmp/remote.git":                                   "/tmp/remote.git",
	}
	for input, want := range cases {
		if got := sanitizeRemoteURL(input); got != want {
			t.Errorf("sanitizeRemoteURL(%q) = %q, want %q", input, got, want)
		}
	}
}
