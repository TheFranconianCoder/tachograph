// Package diffview renders patches for the timeline, the change list and the
// project graph. It is the single place that decides between Git's unified
// diff, delta and difftastic, so every view renders the same way.
package diffview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/TheFranconianCoder/tachograph/internal/difft"
)

// MaxPatchBytes bounds a rendered patch. A hostile or enormous change set must
// not fill the UI or the API.
const MaxPatchBytes = 256 * 1024

// Renderer holds the resolved diff tool and the tab width the UI expects.
type Renderer struct {
	Tool     difft.Tool
	TabWidth int
}

// Request selects what to diff. Exactly one mode is active:
//
//	range         From and To are commit-ish refs
//	worktree-from From is a ref; the working tree is the right side
//	staged        index against HEAD
//	worktree      working tree against the index
//	untracked     one untracked file against the null device
type Request struct {
	Dir          string
	From         string
	To           string
	WorktreeFrom string
	Files        []string
	Staged       bool
	Worktree     bool
	Untracked    string
}

// Result is a rendered patch and the tool that produced it.
type Result struct {
	Patch     string
	Tool      string
	Truncated bool
}

type mode int

const (
	modeRange mode = iota
	modeWorktreeFrom
	modeStaged
	modeWorktree
	modeUntracked
)

func (r Request) mode() (mode, error) {
	selected := 0
	chosen := modeRange
	if strings.TrimSpace(r.From) != "" || strings.TrimSpace(r.To) != "" {
		if strings.TrimSpace(r.From) == "" || strings.TrimSpace(r.To) == "" {
			return 0, errors.New("from and to must be set together")
		}
		selected++
		chosen = modeRange
	}
	if strings.TrimSpace(r.WorktreeFrom) != "" {
		selected++
		chosen = modeWorktreeFrom
	}
	if r.Staged {
		selected++
		chosen = modeStaged
	}
	if r.Worktree {
		selected++
		chosen = modeWorktree
	}
	if r.Untracked != "" {
		selected++
		chosen = modeUntracked
	}
	if selected != 1 {
		return 0, errors.New("exactly one diff mode is required")
	}

	return chosen, nil
}

// Render produces the patch for one request. A missing or failing external
// renderer is not an error: Git's unified diff is the fallback.
func (r Renderer) Render(ctx context.Context, req Request) (Result, error) {
	kind, err := req.mode()
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(req.Dir) == "" {
		return Result{}, errors.New("directory is required")
	}

	tabWidth := difft.NormalizeTabWidth(r.TabWidth)
	theme := Theme(ctx)

	if r.Tool.Enabled() {
		if r.Tool.Name == difft.ModeDelta {
			diff, err := runGit(ctx, req.Dir, plainArgs(req, kind)...)
			if err == nil {
				if text := strings.TrimSpace(diff); text != "" {
					rendered, renderErr := runDelta(ctx, r.Tool.Path, text, theme, tabWidth)
					if renderErr == nil && strings.TrimSpace(rendered) != "" {
						return finish(rendered, "delta"), nil
					}
				}

				return finish(expandDiffTabs(diff, tabWidth), "git"), nil
			}
		} else {
			output, err := runGitEnv(ctx, req.Dir, difftEnv(r.Tool.Path, theme, tabWidth), difftArgs(req, kind)...)
			if err == nil && strings.TrimSpace(output) != "" {
				return finish(output, "difft"), nil
			}
		}
	}

	diff, err := runGit(ctx, req.Dir, plainArgs(req, kind)...)
	if err != nil {
		return Result{}, fmt.Errorf("render diff: %w", err)
	}

	return finish(expandDiffTabs(diff, tabWidth), "git"), nil
}

// finish bounds the patch and reports truncation.
func finish(patch, tool string) Result {
	patch, truncated := Bound(patch)

	return Result{Patch: patch, Tool: tool, Truncated: truncated}
}

// Bound cuts a patch at the byte limit on a line boundary.
func Bound(patch string) (string, bool) {
	if len(patch) <= MaxPatchBytes {
		return patch, false
	}
	cut := strings.LastIndexByte(patch[:MaxPatchBytes], '\n')
	if cut <= 0 {
		cut = MaxPatchBytes
	}

	return patch[:cut], true
}

func (r Request) pathspec() []string {
	if len(r.Files) == 0 {
		return nil
	}
	pathspec := make([]string, 0, len(r.Files)+1)
	pathspec = append(pathspec, "--")
	for _, file := range r.Files {
		pathspec = append(pathspec, LiteralPathspec(file))
	}

	return pathspec
}

// plainArgs is Git's own unified diff, the fallback for every mode.
func plainArgs(req Request, kind mode) []string {
	switch kind {
	case modeRange:
		return withPathspec([]string{"diff", "--find-renames", "--unified=1", "--no-color", "--no-ext-diff", "--no-textconv", req.From, req.To}, req)
	case modeWorktreeFrom:
		return withPathspec([]string{"diff", "--find-renames", "--unified=1", "--no-color", "--no-ext-diff", "--no-textconv", req.WorktreeFrom}, req)
	case modeStaged:
		return withPathspec([]string{"diff", "--cached", "--find-renames", "--unified=1", "--no-color", "--no-ext-diff", "--no-textconv"}, req)
	case modeWorktree:
		return withPathspec([]string{"diff", "--find-renames", "--unified=1", "--no-color", "--no-ext-diff", "--no-textconv"}, req)
	default:
		return []string{"diff", "--no-index", "--find-renames", "--unified=1", "--no-color", "--no-ext-diff", "--no-textconv", "--", os.DevNull, req.Untracked}
	}
}

func withPathspec(base []string, req Request) []string {
	pathspec := req.pathspec()
	args := make([]string, 0, len(base)+len(pathspec))
	args = append(args, base...)

	return append(args, pathspec...)
}

// difftArgs runs difftastic as Git's external diff.
func difftArgs(req Request, kind mode) []string {
	switch kind {
	case modeRange:
		return withPathspec([]string{"diff", "--find-renames", "--unified=1", "--no-textconv", "--ext-diff", req.From, req.To}, req)
	case modeWorktreeFrom:
		return withPathspec([]string{"diff", "--find-renames", "--unified=1", "--no-textconv", "--ext-diff", req.WorktreeFrom}, req)
	case modeStaged:
		return withPathspec([]string{"diff", "--cached", "--find-renames", "--unified=1", "--no-textconv", "--ext-diff"}, req)
	case modeWorktree:
		return withPathspec([]string{"diff", "--find-renames", "--unified=1", "--no-textconv", "--ext-diff"}, req)
	default:
		return []string{"diff", "--no-index", "--find-renames", "--unified=1", "--no-textconv", "--ext-diff", "--", os.DevNull, req.Untracked}
	}
}

func difftEnv(binary, theme string, tabWidth int) []string {
	return []string{
		"GIT_EXTERNAL_DIFF=" + binary,
		"DFT_DISPLAY=inline",
		"DFT_COLOR=always",
		"DFT_WIDTH=160",
		"DFT_CONTEXT=1",
		"DFT_SYNTAX_HIGHLIGHT=on",
		"DFT_BACKGROUND=" + normalizeTheme(theme),
		"DFT_TAB_WIDTH=" + strconv.Itoa(difft.NormalizeTabWidth(tabWidth)),
	}
}

// expandDiffTabs replaces tabs with spaces in Git's unified diff, which has no
// tab-width option of its own.
func expandDiffTabs(diff string, tabWidth int) string {
	return strings.ReplaceAll(diff, "\t", strings.Repeat(" ", difft.NormalizeTabWidth(tabWidth)))
}

// LiteralPathspec disables Git pathspec magic so a file name such as ":foo" is
// matched literally.
func LiteralPathspec(file string) string {
	return ":(literal)" + file
}
