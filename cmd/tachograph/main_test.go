package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/TheFranconianCoder/tachograph/internal/version"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(normalizeFlags(args))
	err := root.Execute()
	return out.String(), err
}

func TestVersionCommand(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}, {"-version"}} {
		out, err := execute(t, args...)
		if err != nil {
			t.Fatalf("%v failed: %v", args, err)
		}
		if strings.TrimSpace(out) != version.Full() {
			t.Fatalf("%v output = %q, want %q", args, out, version.Full())
		}
	}
}

func TestCommandTree(t *testing.T) {
	root := newRootCmd()
	want := map[string]bool{
		"app": true, "open": true, "status": true, "install": true, "uninstall": true,
		"restart": true, "apply": true, "history": true, "shell": true, "graph": true,
		"compare": true, "changes": true, "stage": true, "unstage": true, "commit": true,
		"squash": true, "merge": true, "tag": true, "combine": true, "fetch": true,
		"pull": true, "push": true, "version": true,
	}
	for _, cmd := range root.Commands() {
		delete(want, cmd.Name())
		if cmd.Name() == "completion" {
			t.Fatal("default completion command must be disabled")
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing commands: %v", want)
	}
	if serve, _, err := root.Find([]string{"serve"}); err != nil || serve.Name() != "app" {
		t.Fatalf("serve alias = %v, %v", serve, err)
	}
	for _, args := range [][]string{
		{"history", "init"}, {"history", "snapshot"}, {"tag", "push"},
	} {
		sub, rest, err := root.Find(args)
		if err != nil || len(rest) != 0 {
			t.Fatalf("%v = %v, %v, %v", args, sub, rest, err)
		}
	}
}

func TestHelp(t *testing.T) {
	out, err := execute(t, "--help")
	if err != nil {
		t.Fatalf("help failed: %v", err)
	}
	for _, want := range []string{"history", "tag", "version", "--config", "--port"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
	out, err = execute(t, "commit", "--help")
	if err != nil {
		t.Fatalf("commit help failed: %v", err)
	}
	for _, want := range []string{"--message", "-m", "--amend"} {
		if !strings.Contains(out, want) {
			t.Fatalf("commit help missing %q:\n%s", want, out)
		}
	}
	out, err = execute(t, "history", "init", "--help")
	if err != nil {
		t.Fatalf("history init help failed: %v", err)
	}
	if !strings.Contains(out, "--data-dir") {
		t.Fatalf("history init help missing --data-dir:\n%s", out)
	}
}

func TestUnknownCommand(t *testing.T) {
	if _, err := execute(t, "does-not-exist"); err == nil {
		t.Fatal("unknown command should fail")
	}
	if _, err := execute(t, "history"); err == nil {
		t.Fatal("history without subcommand should fail")
	}
}

func TestValidationBeforeServerContact(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"commit"}, "commit requires -m MESSAGE"},
		{[]string{"squash"}, "squash requires exactly one SOURCE branch"},
		{[]string{"merge"}, "merge requires exactly one SOURCE branch"},
		{[]string{"tag"}, "tag requires NAME [REF]"},
	}
	for _, tc := range cases {
		_, err := execute(t, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v error = %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestNormalizeFlags(t *testing.T) {
	got := normalizeFlags([]string{"-config", "x", "--version", "-m", "msg", "-m=msg", "--", "-config"})
	want := []string{"--config", "x", "--version", "-m", "msg", "-m=msg", "--", "-config"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("normalizeFlags = %v, want %v", got, want)
	}
}
