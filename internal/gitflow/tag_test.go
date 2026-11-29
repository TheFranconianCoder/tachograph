package gitflow

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestTagCreateAndPush(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	head := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))

	result, err := fx.engine.Tag(ctx, TagOptions{
		Path:      fx.main,
		Ref:       "HEAD",
		Name:      "v0.2.0",
		Message:   "release 0.2.0",
		Annotated: true,
		Push:      true,
	})
	if err != nil {
		t.Fatalf("Tag: %v", err)
	}
	if result.Commit != head {
		t.Errorf("commit = %s, want %s", result.Commit, head)
	}
	if got := strings.TrimSpace(git(t, fx.main, "rev-parse", "refs/tags/v0.2.0^{commit}")); got != head {
		t.Errorf("local tag = %s, want %s", got, head)
	}
	if got := strings.TrimSpace(git(t, fx.remote, "rev-parse", "refs/tags/v0.2.0^{commit}")); got != head {
		t.Errorf("remote tag = %s, want %s", got, head)
	}

	if _, err := fx.engine.Tag(ctx, TagOptions{
		Path: fx.main,
		Ref:  "HEAD",
		Name: "v0.2.0",
	}); !errors.Is(err, ErrTagExists) {
		t.Errorf("duplicate tag error = %v, want ErrTagExists", err)
	}
	if _, err := fx.engine.Tag(ctx, TagOptions{
		Path: fx.main,
		Ref:  "HEAD",
		Name: "bad tag",
	}); !errors.Is(err, ErrInvalidTag) {
		t.Errorf("invalid tag error = %v, want ErrInvalidTag", err)
	}
}

func TestLightweightTagIgnoresGPGSignConfig(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	git(t, repo, "config", "tag.gpgSign", "true")
	result, err := NewEngine(Options{}).Tag(ctx, TagOptions{
		Path: repo,
		Ref:  "HEAD",
		Name: "v0.4.0",
	})
	if err != nil {
		t.Fatalf("Tag: %v", err)
	}
	if objectType := strings.TrimSpace(git(t, repo, "cat-file", "-t", "refs/tags/v0.4.0")); objectType != "commit" {
		t.Errorf("tag object = %q, want a lightweight commit tag", objectType)
	}
	if result.Commit == "" {
		t.Errorf("result = %+v", result)
	}
}

func TestTagPushRejectsExistingRemoteTag(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	if _, err := fx.engine.Tag(ctx, TagOptions{
		Path: fx.main,
		Ref:  "HEAD",
		Name: "v0.3.0",
		Push: true,
	}); err != nil {
		t.Fatalf("Tag: %v", err)
	}
	git(t, fx.main, "tag", "-d", "v0.3.0")
	write(t, filepath.Join(fx.main, "next.txt"), "next\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "next")
	if _, err := fx.engine.Tag(ctx, TagOptions{
		Path: fx.main,
		Ref:  "HEAD",
		Name: "v0.3.0",
		Push: true,
	}); !errors.Is(err, ErrTagRejected) {
		t.Errorf("tag push error = %v, want ErrTagRejected", err)
	}
}

func TestDeleteTagLocalAndRemote(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	if _, err := fx.engine.Tag(ctx, TagOptions{
		Path: fx.main,
		Ref:  "HEAD",
		Name: "v0.5.0",
		Push: true,
	}); err != nil {
		t.Fatalf("Tag: %v", err)
	}
	if _, err := fx.engine.DeleteTag(ctx, fx.main, "v0.5.0", "origin"); err != nil {
		t.Fatalf("DeleteTag: %v", err)
	}
	if got := strings.TrimSpace(git(t, fx.main, "tag", "--list", "v0.5.0")); got != "" {
		t.Errorf("local tag still exists: %q", got)
	}
	if got := strings.TrimSpace(git(t, fx.remote, "tag", "--list", "v0.5.0")); got != "" {
		t.Errorf("remote tag still exists: %q", got)
	}
	if _, err := fx.engine.DeleteTag(ctx, fx.main, "v0.5.0", ""); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("missing tag error = %v, want ErrUnknownRef", err)
	}
}

func TestCommitDetailIncludesTags(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	head := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))
	if _, err := fx.engine.Tag(ctx, TagOptions{
		Path: fx.main,
		Ref:  "HEAD",
		Name: "v0.6.0",
	}); err != nil {
		t.Fatalf("Tag: %v", err)
	}
	detail, err := fx.engine.CommitDetail(ctx, fx.main, head, nil)
	if err != nil {
		t.Fatalf("CommitDetail: %v", err)
	}
	if len(detail.Tags) != 1 || detail.Tags[0] != "v0.6.0" {
		t.Errorf("tags = %v, want [v0.6.0]", detail.Tags)
	}
}

func TestDeleteLocalOnlyTagWithRemoteOption(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	if _, err := fx.engine.Tag(ctx, TagOptions{
		Path: fx.main,
		Ref:  "HEAD",
		Name: "v0.7.0",
	}); err != nil {
		t.Fatalf("Tag: %v", err)
	}
	if _, err := fx.engine.DeleteTag(ctx, fx.main, "v0.7.0", "origin"); err != nil {
		t.Fatalf("DeleteTag: %v", err)
	}
	if got := strings.TrimSpace(git(t, fx.main, "tag", "--list", "v0.7.0")); got != "" {
		t.Errorf("local tag still exists: %q", got)
	}
}
