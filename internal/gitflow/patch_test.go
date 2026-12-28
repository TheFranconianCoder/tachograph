package gitflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyFilePatchStagesSelectedAddition(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "lines.txt"
	write(t, filepath.Join(fx.main, file), "a\nb\nc\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add lines")
	write(t, filepath.Join(fx.main, file), "a\nb\nc\none\ntwo\n")

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	index, ok := findPatchLine(preview, "add", "two")
	if !ok {
		t.Fatalf("preview has no 'two' addition: %+v", preview.Hunks)
	}
	result, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	})
	if err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	if !strings.Contains(result.Output, "1 line") {
		t.Errorf("result = %+v", result)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "a\nb\nc\ntwo\n" {
		t.Errorf("index content = %q", got)
	}
	if got := readFile(t, filepath.Join(fx.main, file)); got != "a\nb\nc\none\ntwo\n" {
		t.Errorf("worktree content = %q", got)
	}
	if got := strings.TrimSpace(git(t, fx.main, "diff", "--", file)); !strings.Contains(got, "+one") || strings.Contains(got, "+two") {
		t.Errorf("remaining unstaged diff = %q", got)
	}
}

func TestApplyFilePatchStagesSelectedDeletion(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "lines.txt"
	write(t, filepath.Join(fx.main, file), "alpha\nbeta\ngamma\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add lines")
	write(t, filepath.Join(fx.main, file), "alpha\ngamma\n")

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	index, ok := findPatchLine(preview, "del", "beta")
	if !ok {
		t.Fatalf("preview has no beta deletion: %+v", preview.Hunks)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	}); err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "alpha\ngamma\n" {
		t.Errorf("index content = %q", got)
	}
}

func TestApplyFilePatchUnstagesSelectedAddition(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "lines.txt"
	write(t, filepath.Join(fx.main, file), "a\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add lines")
	write(t, filepath.Join(fx.main, file), "a\none\ntwo\n")
	git(t, fx.main, "add", "--", file)

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, true)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	index, ok := findPatchLine(preview, "add", "one")
	if !ok {
		t.Fatalf("preview has no one addition: %+v", preview.Hunks)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, true, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	}); err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "a\ntwo\n" {
		t.Errorf("index content = %q", got)
	}
	if got := readFile(t, filepath.Join(fx.main, file)); got != "a\none\ntwo\n" {
		t.Errorf("worktree content = %q", got)
	}
}

func TestApplyFilePatchUnstagesSelectedDeletion(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "lines.txt"
	write(t, filepath.Join(fx.main, file), "alpha\nbeta\ngamma\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add lines")
	write(t, filepath.Join(fx.main, file), "alpha\ngamma\n")
	git(t, fx.main, "add", "--", file)

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, true)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	index, ok := findPatchLine(preview, "del", "beta")
	if !ok {
		t.Fatalf("preview has no beta deletion: %+v", preview.Hunks)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, true, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	}); err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "alpha\nbeta\ngamma\n" {
		t.Errorf("index content = %q", got)
	}
	if got := readFile(t, filepath.Join(fx.main, file)); got != "alpha\ngamma\n" {
		t.Errorf("worktree content = %q", got)
	}
}

func TestApplyFilePatchMultipleHunks(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "many.txt"
	lines := make([]string, 20)
	for index := range lines {
		lines[index] = "line " + string(rune('a'+index))
	}
	write(t, filepath.Join(fx.main, file), strings.Join(lines, "\n")+"\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add many lines")
	lines[1] = "line B changed"
	lines[17] = "line R changed"
	write(t, filepath.Join(fx.main, file), strings.Join(lines, "\n")+"\n")

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	if len(preview.Hunks) != 2 {
		t.Fatalf("hunks = %d, want 2: %+v", len(preview.Hunks), preview.Hunks)
	}
	selection := make([]HunkSelection, 0, 1)
	for _, hunk := range preview.Hunks[:1] {
		selected := []int{}
		for _, line := range hunk.Lines {
			if line.Kind == "add" || line.Kind == "del" {
				selected = append(selected, line.Index)
			}
		}
		selection = append(selection, HunkSelection{Hunk: hunk.Index, Lines: selected})
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, selection); err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	index := git(t, fx.main, "show", ":"+file)
	if !strings.Contains(index, "line B changed") {
		t.Errorf("index is missing the first hunk: %q", index)
	}
	if strings.Contains(index, "line R changed") {
		t.Errorf("index contains the second hunk: %q", index)
	}
	if !strings.Contains(readFile(t, filepath.Join(fx.main, file)), "line R changed") {
		t.Error("worktree is missing the second hunk")
	}
}

func TestApplyFilePatchRejectsChangedPatch(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "lines.txt"
	write(t, filepath.Join(fx.main, file), "a\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add lines")
	write(t, filepath.Join(fx.main, file), "a\none\n")
	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	index, _ := findPatchLine(preview, "add", "one")
	write(t, filepath.Join(fx.main, file), "a\none\ntwo\n")
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	}); !errors.Is(err, ErrPatchChanged) {
		t.Errorf("error = %v, want ErrPatchChanged", err)
	}
}

func TestApplyFilePatchFullSelectionFallsBackToWholeFile(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "lines.txt"
	write(t, filepath.Join(fx.main, file), "a\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add lines")
	write(t, filepath.Join(fx.main, file), "a\none\ntwo\n")
	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	selected := make([]HunkSelection, 0, len(preview.Hunks))
	for _, hunk := range preview.Hunks {
		lines := []int{}
		for _, line := range hunk.Lines {
			if line.Kind == "add" || line.Kind == "del" {
				lines = append(lines, line.Index)
			}
		}
		selected = append(selected, HunkSelection{Hunk: hunk.Index, Lines: lines})
	}
	result, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, selected)
	if err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	if !strings.Contains(result.Output, "staged 1 file") {
		t.Errorf("result = %+v", result)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "a\none\ntwo\n" {
		t.Errorf("index content = %q", got)
	}
}

func TestApplyFilePatchRequiresWholeHunkAtMissingFinalNewline(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "nonewline.txt"
	write(t, filepath.Join(fx.main, file), "alpha\nbeta")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add no-newline file")
	write(t, filepath.Join(fx.main, file), "alpha\nBETA\nGAMMA")

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	if !hasPatchKind(preview, "nonewline") {
		t.Fatalf("preview has no no-newline marker: %+v", preview.Hunks)
	}
	index, ok := findPatchLine(preview, "add", "GAMMA")
	if !ok {
		t.Fatalf("preview has no GAMMA addition: %+v", preview.Hunks)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	}); !errors.Is(err, ErrPatchUnsupported) {
		t.Errorf("partial no-newline error = %v, want ErrPatchUnsupported", err)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "alpha\nbeta" {
		t.Errorf("index changed after a rejected patch: %q", got)
	}
}

func TestFilePatchUnsupportedChanges(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	write(t, filepath.Join(fx.main, "new.txt"), "new\n")
	git(t, fx.main, "add", "--", "new.txt")
	preview, err := fx.engine.FilePatch(ctx, fx.main, "new.txt", true)
	if err != nil {
		t.Fatalf("FilePatch(new): %v", err)
	}
	if preview.Unsupported == "" {
		t.Error("new staged file is not marked unsupported")
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, "new.txt", true, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{1}},
	}); !errors.Is(err, ErrPatchUnsupported) {
		t.Errorf("new file error = %v, want ErrPatchUnsupported", err)
	}

	if err := os.Remove(filepath.Join(fx.feature, "feature.txt")); err != nil {
		t.Fatal(err)
	}
	preview, err = fx.engine.FilePatch(ctx, fx.feature, "feature.txt", false)
	if err != nil {
		t.Fatalf("FilePatch(deleted): %v", err)
	}
	if preview.Unsupported == "" {
		t.Error("deleted worktree file is not marked unsupported")
	}
}

func TestApplyFilePatchRejectsEmptyOrInvalidSelection(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "lines.txt"
	write(t, filepath.Join(fx.main, file), "a\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add lines")
	write(t, filepath.Join(fx.main, file), "a\none\n")
	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, nil); !errors.Is(err, ErrNothingToStage) {
		t.Errorf("empty selection error = %v, want ErrNothingToStage", err)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
		{Hunk: 99, Lines: []int{0}},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("unknown hunk error = %v, want ErrInvalidInput", err)
	}
	contextIndex := -1
	for _, hunk := range preview.Hunks {
		for _, line := range hunk.Lines {
			if line.Kind == "context" {
				contextIndex = line.Index
			}
		}
	}
	if contextIndex >= 0 {
		if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
			{Hunk: 0, Lines: []int{contextIndex}},
		}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("context line error = %v, want ErrInvalidInput", err)
		}
	}
}

func TestApplyFilePatchSingleLineFile(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "single.txt"
	write(t, filepath.Join(fx.main, file), "old\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add single line")
	write(t, filepath.Join(fx.main, file), "new\n")

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	index, ok := findPatchLine(preview, "add", "new")
	if !ok {
		t.Fatalf("preview has no new addition: %+v", preview.Hunks)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	}); err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "old\nnew\n" {
		t.Errorf("index content = %q", got)
	}
}

func TestApplyFilePatchSpaceInPath(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "space name.txt"
	write(t, filepath.Join(fx.main, file), "a\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "add spaced file")
	write(t, filepath.Join(fx.main, file), "a\none\ntwo\n")

	preview, err := fx.engine.FilePatch(ctx, fx.main, file, false)
	if err != nil {
		t.Fatalf("FilePatch: %v", err)
	}
	index, ok := findPatchLine(preview, "add", "two")
	if !ok {
		t.Fatalf("preview has no two addition: %+v", preview.Hunks)
	}
	if _, err := fx.engine.ApplyFilePatch(ctx, fx.main, file, false, preview.Fingerprint, []HunkSelection{
		{Hunk: 0, Lines: []int{index}},
	}); err != nil {
		t.Fatalf("ApplyFilePatch: %v", err)
	}
	if got := git(t, fx.main, "show", ":"+file); got != "a\ntwo\n" {
		t.Errorf("index content = %q", got)
	}
}

func findPatchLine(patch FilePatch, kind, text string) (int, bool) {
	for _, hunk := range patch.Hunks {
		for _, line := range hunk.Lines {
			if line.Kind == kind && line.Text == text {
				return line.Index, true
			}
		}
	}

	return 0, false
}

func hasPatchKind(patch FilePatch, kind string) bool {
	for _, hunk := range patch.Hunks {
		for _, line := range hunk.Lines {
			if line.Kind == kind {
				return true
			}
		}
	}

	return false
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}
