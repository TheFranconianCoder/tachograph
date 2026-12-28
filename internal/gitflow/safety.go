package gitflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Safety describes the conditions that keep the Changes safety banner visible.
type Safety struct {
	GitignoreMissing bool     `json:"gitignoreMissing"`
	StagedBinary     []string `json:"stagedBinary"`
}

// Safety checks the worktree for a missing root .gitignore and staged binary
// files. The caller combines it with the known secret-path rules.
func (e *Engine) Safety(ctx context.Context, worktreePath string) (Safety, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Safety{}, err
	}
	safety := Safety{StagedBinary: []string{}}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); err != nil {
		if !os.IsNotExist(err) {
			return Safety{}, fmt.Errorf("read .gitignore: %w", err)
		}
		safety.GitignoreMissing = true
	}

	output, err := e.read(ctx, dir, "diff", "--cached", "--numstat", "-z")
	if err != nil {
		return Safety{}, fmt.Errorf("read staged files: %w", err)
	}
	for _, record := range strings.Split(output, "\x00") {
		if record == "" {
			continue
		}
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 || fields[0] != "-" || fields[1] != "-" {
			continue
		}
		safety.StagedBinary = append(safety.StagedBinary, fields[2])
	}
	sort.Strings(safety.StagedBinary)

	return safety, nil
}
