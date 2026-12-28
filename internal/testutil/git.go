// Package testutil holds helpers shared by tests.
package testutil

import "os"

// GitEnv is the environment every Git invocation in a test must add.
//
// It isolates the suite from the developer's machine: the global and system
// configuration is ignored (signing defaults, hooks paths, init templates,
// aliases) and nothing can wait for a terminal - no credential prompt, no
// editor, no sequence editor. Without this, a machine with tag.gpgSign=true
// turns the fixture's `git tag` into an editor call that stops the whole test
// run. See ADR 0004.
func GitEnv() []string {
	return []string{
		"LC_ALL=C",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=true",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"EDITOR=true",
		"VISUAL=true",
	}
}

// ApplyGitEnv applies GitEnv to the test process, so tests that run Git through
// production code (the engine, the history store) are isolated as well.
func ApplyGitEnv() {
	for _, entry := range GitEnv() {
		for i := 0; i < len(entry); i++ {
			if entry[i] != '=' {
				continue
			}
			if err := os.Setenv(entry[:i], entry[i+1:]); err != nil {
				panic(err)
			}

			break
		}
	}
}
