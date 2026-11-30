package gitflow

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestIgnoreOptions(t *testing.T) {
	tests := []struct {
		name string
		file string
		want []string
	}{
		{
			name: "nested file with extension",
			file: "src/generated/output.log",
			want: []string{
				"/src/generated/output.log",
				"output.log",
				"/src/generated/",
				"/src/generated/*.log",
				"*.log",
				"generated/",
			},
		},
		{
			name: "root file with extension",
			file: "README.md",
			want: []string{"/README.md", "README.md", "/*.md", "*.md"},
		},
		{
			name: "root file without extension",
			file: "Makefile",
			want: []string{"/Makefile", "Makefile"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			options := ignoreOptions(test.file)
			got := make([]string, 0, len(options))
			for _, option := range options {
				got = append(got, option.Pattern)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("patterns = %v, want %v", got, test.want)
			}
		})
	}
}

func TestIgnoreWritesPatternOnce(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "generated/output.log"
	mustMkdir(t, filepath.Join(fx.main, "generated"))
	write(t, filepath.Join(fx.main, filepath.FromSlash(file)), "generated\n")

	preview, err := fx.engine.IgnorePreview(ctx, fx.main, file)
	if err != nil {
		t.Fatalf("IgnorePreview: %v", err)
	}
	if preview.File != file || len(preview.Patterns) == 0 {
		t.Fatalf("preview = %+v", preview)
	}
	pattern := preview.Patterns[0].Pattern
	if _, err := fx.engine.Ignore(ctx, fx.main, file, pattern); err != nil {
		t.Fatalf("Ignore: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(fx.main, ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if strings.Count(string(content), pattern+"\n") != 1 {
		t.Fatalf(".gitignore = %q, want one %q line", content, pattern)
	}
	changes, err := fx.engine.Changes(ctx, fx.main)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	for _, change := range changes {
		if change.Path == file {
			t.Errorf("%s is still a change after it was ignored", file)
		}
	}
}

func TestIgnoreRejectsTrackedFile(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	if _, err := fx.engine.IgnorePreview(ctx, fx.main, "base.txt"); err == nil {
		t.Fatal("IgnorePreview accepted a tracked file")
	}
	if _, err := fx.engine.Ignore(ctx, fx.main, "base.txt", "base.txt"); err == nil {
		t.Fatal("Ignore accepted a tracked file")
	}
}

func TestIgnoreRejectsUnknownPattern(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	file := "generated/output.log"
	mustMkdir(t, filepath.Join(fx.main, "generated"))
	write(t, filepath.Join(fx.main, filepath.FromSlash(file)), "generated\n")
	if _, err := fx.engine.Ignore(ctx, fx.main, file, "*.tmp"); err == nil {
		t.Fatal("Ignore accepted a pattern that was not previewed")
	}
}
