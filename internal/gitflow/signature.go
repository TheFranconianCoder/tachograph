package gitflow

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Signature statuses reported by Git's %G? placeholder:
//
//	G good signature          B bad signature
//	U good, unknown validity  X good but expired
//	Y good, key expired       R good, key revoked
//	E cannot verify (missing key or signer config)
//	N no signature
//
// Git reports N for an SSH-signed commit when gpg.ssh.allowedSignersFile is
// not configured, even though the commit carries a gpgsig header. The graph
// therefore checks the raw commit object as well and turns such a commit into
// E ("signed, not verified") instead of hiding it.
//
// An unsigned commit is represented by empty fields, not "N", so the JSON and
// the UI stay quiet for the common case.

// normalizeSignature trims Git's placeholders and drops the unsigned marker.
func normalizeSignature(status, signer string) (string, string) {
	status = strings.TrimSpace(status)
	signer = strings.TrimSpace(signer)
	if status == "" || status == "N" {
		return "", ""
	}

	return status, signer
}

// markUnverifiedSignatures upgrades commits whose %G? was empty to "E" when
// their object carries a signature. This is the SSH case without a configured
// allowedSignersFile: the signature exists, Git just cannot verify it.
func markUnverifiedSignatures(ctx context.Context, e *Engine, dir string, commits []GraphCommit) {
	var unverified []string
	for index := range commits {
		if commits[index].Signature == "" {
			unverified = append(unverified, commits[index].Hash)
		}
	}
	signed := e.detectSignedCommits(ctx, dir, unverified)
	for index := range commits {
		if commits[index].Signature == "" && signed[commits[index].Hash] {
			commits[index].Signature = "E"
		}
	}
}

// detectSignedCommits reads the commit objects in one batch and reports which
// carry a signature header. It is the fallback for %G? = N, where Git cannot
// tell a signed commit apart from an unsigned one.
func (e *Engine) detectSignedCommits(ctx context.Context, dir string, hashes []string) map[string]bool {
	if len(hashes) == 0 {
		return nil
	}
	ctx, cancel := e.context(ctx)
	defer cancel()

	if absolute, err := filepath.Abs(dir); err == nil {
		dir = absolute
	}
	command := exec.CommandContext(ctx, "git",
		"-c", "log.showSignature=false", "-C", dir, "cat-file", "--batch")
	command.Dir = dir
	command.Env = e.commandEnv(dir)
	command.Stdin = strings.NewReader(strings.Join(hashes, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return nil
	}
	signed, err := parseSignedObjects(stdout.Bytes())
	if err != nil {
		return nil
	}

	return signed
}

// parseSignedObjects parses `git cat-file --batch` output.
func parseSignedObjects(data []byte) (map[string]bool, error) {
	signed := make(map[string]bool)
	offset := 0
	for offset < len(data) {
		lineEnd := bytes.IndexByte(data[offset:], '\n')
		if lineEnd < 0 {
			break
		}
		header := strings.TrimSpace(string(data[offset : offset+lineEnd]))
		offset += lineEnd + 1

		fields := strings.Fields(header)
		if len(fields) != 3 {
			// "<oid> missing" or another non-object line.
			continue
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 {
			return nil, fmt.Errorf("unexpected cat-file header %q", header)
		}
		if size > len(data)-offset {
			return nil, fmt.Errorf("truncated cat-file output for %s", fields[0])
		}
		content := data[offset : offset+size]
		offset += size
		if offset < len(data) && data[offset] == '\n' {
			offset++
		}
		if fields[1] == "commit" && commitHasSignature(content) {
			signed[fields[0]] = true
		}
	}

	return signed, nil
}

// commitHasSignature inspects the object headers for a gpgsig field.
func commitHasSignature(content []byte) bool {
	headers := content
	if end := bytes.Index(content, []byte("\n\n")); end >= 0 {
		headers = content[:end]
	}
	for _, line := range bytes.Split(headers, []byte("\n")) {
		if bytes.HasPrefix(line, []byte("gpgsig ")) || bytes.HasPrefix(line, []byte("gpgsig-sha256 ")) {
			return true
		}
	}

	return false
}
