package gitflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/TheFranconianCoder/tachograph/internal/diffview"
)

// PatchLine is one line of a parsed unified diff. Only add and del lines can
// be selected for partial staging.
type PatchLine struct {
	Index   int    `json:"index"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	OldLine int    `json:"oldLine,omitempty"`
	NewLine int    `json:"newLine,omitempty"`
}

// PatchHunk is one hunk of a parsed file patch.
type PatchHunk struct {
	Index    int         `json:"index"`
	Header   string      `json:"header"`
	OldStart int         `json:"oldStart"`
	OldCount int         `json:"oldCount"`
	NewStart int         `json:"newStart"`
	NewCount int         `json:"newCount"`
	Lines    []PatchLine `json:"lines"`
}

// FilePatch is the raw patch of one file side, prepared for line selection.
type FilePatch struct {
	File        string      `json:"file"`
	Staged      bool        `json:"staged"`
	Fingerprint string      `json:"fingerprint"`
	Hunks       []PatchHunk `json:"hunks"`
	Unsupported string      `json:"unsupported,omitempty"`
}

// HunkSelection is the selected lines of one hunk. A whole-hunk selection
// simply lists every change line of the hunk.
type HunkSelection struct {
	Hunk  int   `json:"hunk"`
	Lines []int `json:"lines"`
}

type parsedPatch struct {
	file        string
	staged      bool
	fingerprint string
	header      []string
	hunks       []parsedHunk
	unsupported string
}

type parsedHunk struct {
	index    int
	header   string
	oldStart int
	oldCount int
	newStart int
	newCount int
	lines    []parsedLine
}

type parsedLine struct {
	index int
	kind  string
	text  string
	old   int
	new   int
}

var hunkHeaderPattern = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`)

// FilePatch reads the raw unified diff for one file and side. It never changes
// the index. Untracked files have no unstaged diff and are staged as a whole.
func (e *Engine) FilePatch(ctx context.Context, worktreePath, file string, staged bool) (FilePatch, error) {
	parsed, err := e.loadFilePatch(ctx, worktreePath, file, staged)
	if err != nil {
		return FilePatch{}, err
	}
	patch := FilePatch{
		File:        parsed.file,
		Staged:      parsed.staged,
		Fingerprint: parsed.fingerprint,
		Hunks:       make([]PatchHunk, 0, len(parsed.hunks)),
		Unsupported: parsed.unsupported,
	}
	for _, hunk := range parsed.hunks {
		item := PatchHunk{
			Index:    hunk.index,
			Header:   hunk.header,
			OldStart: hunk.oldStart,
			OldCount: hunk.oldCount,
			NewStart: hunk.newStart,
			NewCount: hunk.newCount,
			Lines:    make([]PatchLine, 0, len(hunk.lines)),
		}
		for _, line := range hunk.lines {
			item.Lines = append(item.Lines, PatchLine{
				Index:   line.index,
				Kind:    line.kind,
				Text:    line.text,
				OldLine: line.old,
				NewLine: line.new,
			})
		}
		patch.Hunks = append(patch.Hunks, item)
	}

	return patch, nil
}

// ApplyFilePatch stages or unstages the selected lines. A selection that
// covers every change line falls back to the whole-file operation, which also
// handles new and deleted files correctly.
func (e *Engine) ApplyFilePatch(ctx context.Context, worktreePath, file string, staged bool, fingerprint string, selection []HunkSelection) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	parsed, err := e.loadFilePatch(ctx, worktreePath, file, staged)
	if err != nil {
		return Result{}, err
	}
	if fingerprint != "" && fingerprint != parsed.fingerprint {
		return Result{}, ErrPatchChanged
	}
	if parsed.unsupported != "" {
		return Result{}, fmt.Errorf("%w: %s", ErrPatchUnsupported, parsed.unsupported)
	}
	selected, total, count, err := normalizePatchSelection(parsed, selection)
	if err != nil {
		return Result{}, err
	}
	if count == total {
		if staged {
			return e.Unstage(ctx, worktreePath, []string{parsed.file}, false)
		}

		return e.Stage(ctx, worktreePath, []string{parsed.file}, false)
	}
	patch, err := parsed.build(selected, staged)
	if err != nil {
		return Result{}, err
	}
	if _, err := e.runInput(ctx, dir, patch, "apply", "--cached", "--whitespace=nowarn", "-"); err != nil {
		return Result{}, fmt.Errorf("apply partial patch: %w", err)
	}
	action := "staged"
	if staged {
		action = "unstaged"
	}

	return Result{
		State:  "succeeded",
		Output: fmt.Sprintf("%s %d %s in %s", action, count, plural(count, "line", "lines"), parsed.file),
	}, nil
}

func (e *Engine) loadFilePatch(ctx context.Context, worktreePath, file string, staged bool) (parsedPatch, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return parsedPatch{}, err
	}
	cleaned, ok := cleanFilePath(file)
	if !ok {
		return parsedPatch{}, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
	}
	args := []string{
		"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--unified=3",
	}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", diffview.LiteralPathspec(cleaned))
	raw, stderr, err := e.raw(ctx, dir, args...)
	if err != nil {
		return parsedPatch{}, fmt.Errorf("read file patch: %w (%s)", err, strings.TrimSpace(stderr))
	}

	return parseFilePatch(raw, cleaned, staged), nil
}

func parseFilePatch(raw, file string, staged bool) parsedPatch {
	sum := sha256.Sum256([]byte(raw))
	parsed := parsedPatch{
		file:        file,
		staged:      staged,
		fingerprint: hex.EncodeToString(sum[:]),
	}
	if strings.TrimSpace(raw) == "" {
		return parsed
	}
	if len(raw) > diffview.MaxPatchBytes {
		parsed.unsupported = "the patch is too large for line staging"

		return parsed
	}
	lines := strings.Split(raw, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	diffHeaders := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			diffHeaders++

			continue
		}
		switch {
		case strings.HasPrefix(line, "Binary files "), line == "GIT binary patch":
			parsed.unsupported = "binary files cannot be staged by line"
		case strings.HasPrefix(line, "new file mode "):
			parsed.unsupported = "new files are staged as a whole"
		case strings.HasPrefix(line, "deleted file mode "):
			parsed.unsupported = "deleted files are staged as a whole"
		case strings.HasPrefix(line, "rename from "), strings.HasPrefix(line, "rename to "),
			strings.HasPrefix(line, "copy from "), strings.HasPrefix(line, "copy to "):
			parsed.unsupported = "renamed or copied files are staged as a whole"
		}
	}
	if diffHeaders > 1 {
		parsed.unsupported = "the patch contains more than one file"
	}
	if parsed.unsupported != "" {
		return parsed
	}

	firstHunk := -1
	for index, line := range lines {
		if strings.HasPrefix(line, "@@ ") {
			firstHunk = index

			break
		}
		parsed.header = append(parsed.header, line)
	}
	if firstHunk < 0 {
		parsed.unsupported = "this change has no textual lines to stage"

		return parsed
	}

	hunkIndex := 0
	for index := firstHunk; index < len(lines); {
		header := lines[index]
		oldStart, oldCount, newStart, newCount, ok := parseHunkHeader(header)
		if !ok {
			parsed.unsupported = "could not parse the file patch"

			return parsed
		}
		index++
		hunk := parsedHunk{
			index:    hunkIndex,
			header:   header,
			oldStart: oldStart,
			oldCount: oldCount,
			newStart: newStart,
			newCount: newCount,
		}
		lineNumber := 0
		for index < len(lines) {
			line := lines[index]
			if strings.HasPrefix(line, "@@ ") || strings.HasPrefix(line, "diff --git ") {
				break
			}
			index++
			if line == "" {
				continue
			}
			item := parsedLine{index: lineNumber, text: line[1:]}
			switch line[0] {
			case ' ':
				item.kind = "context"
				item.old = oldStart
				item.new = newStart
				oldStart++
				newStart++
			case '+':
				item.kind = "add"
				item.new = newStart
				newStart++
			case '-':
				item.kind = "del"
				item.old = oldStart
				oldStart++
			case '\\':
				item.kind = "nonewline"
			default:
				parsed.unsupported = "could not parse the file patch"

				return parsed
			}
			hunk.lines = append(hunk.lines, item)
			lineNumber++
		}
		parsed.hunks = append(parsed.hunks, hunk)
		hunkIndex++
	}

	return parsed
}

func parseHunkHeader(line string) (oldStart, oldCount, newStart, newCount int, ok bool) {
	match := hunkHeaderPattern.FindStringSubmatch(line)
	if match == nil {
		return 0, 0, 0, 0, false
	}
	var err error
	oldStart, err = strconv.Atoi(match[1])
	if err != nil {
		return 0, 0, 0, 0, false
	}
	oldCount = 1
	if match[2] != "" {
		oldCount, err = strconv.Atoi(match[2])
		if err != nil {
			return 0, 0, 0, 0, false
		}
	}
	newStart, err = strconv.Atoi(match[3])
	if err != nil {
		return 0, 0, 0, 0, false
	}
	newCount = 1
	if match[4] != "" {
		newCount, err = strconv.Atoi(match[4])
		if err != nil {
			return 0, 0, 0, 0, false
		}
	}

	return oldStart, oldCount, newStart, newCount, true
}

func normalizePatchSelection(parsed parsedPatch, selection []HunkSelection) (map[int]map[int]bool, int, int, error) {
	hunks := make(map[int]parsedHunk, len(parsed.hunks))
	lines := make(map[int]map[int]parsedLine, len(parsed.hunks))
	total := 0
	for _, hunk := range parsed.hunks {
		hunks[hunk.index] = hunk
		lines[hunk.index] = make(map[int]parsedLine, len(hunk.lines))
		for _, line := range hunk.lines {
			lines[hunk.index][line.index] = line
			if line.kind == "add" || line.kind == "del" {
				total++
			}
		}
	}
	selected := make(map[int]map[int]bool, len(selection))
	count := 0
	for _, item := range selection {
		if _, ok := hunks[item.Hunk]; !ok {
			return nil, 0, 0, fmt.Errorf("%w: unknown hunk %d", ErrInvalidInput, item.Hunk)
		}
		for _, index := range item.Lines {
			line, ok := lines[item.Hunk][index]
			if !ok {
				return nil, 0, 0, fmt.Errorf("%w: unknown line %d in hunk %d", ErrInvalidInput, index, item.Hunk)
			}
			if line.kind != "add" && line.kind != "del" {
				return nil, 0, 0, fmt.Errorf("%w: only added or deleted lines can be selected", ErrInvalidInput)
			}
			if selected[item.Hunk] == nil {
				selected[item.Hunk] = make(map[int]bool)
			}
			if !selected[item.Hunk][index] {
				selected[item.Hunk][index] = true
				count++
			}
		}
	}
	if count == 0 {
		return nil, total, 0, ErrNothingToStage
	}

	return selected, total, count, nil
}

func hasNoNewlineMarker(hunk parsedHunk) bool {
	for _, line := range hunk.lines {
		if line.kind == "nonewline" {
			return true
		}
	}

	return false
}

func countHunkChanges(hunk parsedHunk) int {
	count := 0
	for _, line := range hunk.lines {
		if line.kind == "add" || line.kind == "del" {
			count++
		}
	}

	return count
}

func (p parsedPatch) build(selected map[int]map[int]bool, reverse bool) (string, error) {
	var builder strings.Builder
	for _, line := range p.header {
		if strings.HasPrefix(line, "old mode ") || strings.HasPrefix(line, "new mode ") ||
			strings.HasPrefix(line, "similarity index ") || strings.HasPrefix(line, "dissimilarity index ") {
			continue
		}
		builder.WriteString(line)
		builder.WriteByte('\n')
	}
	offset := 0
	built := 0
	for _, hunk := range p.hunks {
		lines := selected[hunk.index]
		if len(lines) == 0 {
			continue
		}
		if hasNoNewlineMarker(hunk) && countHunkChanges(hunk) > len(lines) {
			return "", fmt.Errorf("%w: select the whole hunk around a missing final newline", ErrPatchUnsupported)
		}
		var body strings.Builder
		oldCount, newCount := 0, 0
		lastIncluded := true
		for _, line := range hunk.lines {
			switch line.kind {
			case "context":
				body.WriteString(" ")
				body.WriteString(line.text)
				body.WriteByte('\n')
				oldCount++
				newCount++
				lastIncluded = true
			case "add":
				if reverse {
					if lines[line.index] {
						body.WriteString("-")
						body.WriteString(line.text)
						body.WriteByte('\n')
						oldCount++
					} else {
						body.WriteString(" ")
						body.WriteString(line.text)
						body.WriteByte('\n')
						oldCount++
						newCount++
					}
					lastIncluded = true
				} else if lines[line.index] {
					body.WriteString("+")
					body.WriteString(line.text)
					body.WriteByte('\n')
					newCount++
					lastIncluded = true
				} else {
					lastIncluded = false
				}
			case "del":
				if reverse {
					if lines[line.index] {
						body.WriteString("+")
						body.WriteString(line.text)
						body.WriteByte('\n')
						newCount++
						lastIncluded = true
					} else {
						lastIncluded = false
					}
				} else if lines[line.index] {
					body.WriteString("-")
					body.WriteString(line.text)
					body.WriteByte('\n')
					oldCount++
					lastIncluded = true
				} else {
					body.WriteString(" ")
					body.WriteString(line.text)
					body.WriteByte('\n')
					oldCount++
					newCount++
					lastIncluded = true
				}
			case "nonewline":
				if lastIncluded {
					body.WriteString("\\")
					body.WriteString(line.text)
					body.WriteByte('\n')
				}
			}
		}
		if oldCount == 0 && newCount == 0 {
			continue
		}
		newStart := hunk.oldStart + offset
		switch {
		case oldCount == 0:
			newStart = hunk.oldStart + offset + 1
		case newCount == 0 && newStart > 0:
			newStart--
		}
		fmt.Fprintf(&builder, "@@ -%d,%d +%d,%d @@\n", hunk.oldStart, oldCount, newStart, newCount)
		builder.WriteString(body.String())
		offset += newCount - oldCount
		built++
	}
	if built == 0 {
		return "", ErrNothingToStage
	}

	return builder.String(), nil
}
