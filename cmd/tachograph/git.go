package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/app"
	"github.com/TheFranconianCoder/tachograph/internal/gitflow"
	"github.com/TheFranconianCoder/tachograph/internal/shell"
)

// currentProject resolves the running app's project for the working directory.
// The CLI acts as a client of the service, exactly like apply and shell.
func currentProject(port int) (shell.Candidate, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var (
		status shell.Status
		err    error
	)
	if activeConfigPath != "" {
		var base string
		base, _, err = serviceBase(activeConfigPath)
		if err != nil {
			return shell.Candidate{}, fmt.Errorf("portier status: %w", err)
		}
		if base != "" {
			status, err = shell.FetchURL(ctx, base)
		} else {
			status, err = shell.Fetch(ctx, port)
		}
	} else {
		status, err = shell.Fetch(ctx, port)
	}
	if err != nil {
		return shell.Candidate{}, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return shell.Candidate{}, fmt.Errorf("resolve current directory: %w", err)
	}
	current, ok := shell.Current(shell.Candidates(status), cwd)
	if !ok {
		return shell.Candidate{}, fmt.Errorf("%s is not inside a managed worktree; add a root that contains it in Tachograph", cwd)
	}
	if current.ProjectID == "" {
		return shell.Candidate{}, errors.New("the running Tachograph did not report a project id; restart the app")
	}
	return current, nil
}

// gitGet reads one project-scoped endpoint and decodes it into target.
func gitGet(port int, path string, query url.Values, target any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	endpoint := fmt.Sprintf("http://127.0.0.1:%d%s?%s", port, path, query.Encode())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	if err != nil {
		return fmt.Errorf("tachograph is not running: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read %s response: %w", path, err)
	}
	if response.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &failure) == nil && failure.Error != "" {
			return errors.New(failure.Error)
		}
		return fmt.Errorf("request returned %s: %s", response.Status, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decode %s response: %w", path, err)
	}
	return nil
}

func printJSON(value any) error {
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(pretty))
	return nil
}

// splitInterspersed lets the git verbs accept flags before or after their
// positional refs, matching the documented `compare main feature --json` shape.
// Go's flag package stops at the first positional argument.
func splitInterspersed(args []string, valueFlags map[string]bool) (flagArgs, positional []string) {
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			positional = append(positional, args[index+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional = append(positional, arg)
			continue
		}
		flagArgs = append(flagArgs, arg)
		name := arg
		if equals := strings.Index(arg, "="); equals >= 0 {
			name = arg[:equals]
		}
		if !strings.Contains(arg, "=") && valueFlags[name] && index+1 < len(args) {
			index++
			flagArgs = append(flagArgs, args[index])
		}
	}
	return flagArgs, positional
}

func cmdGraph(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("graph", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	limit := flags.Int("limit", 0, "commit window; defaults to git.graphLimit")
	asJSON := flags.Bool("json", false, "print the structured graph")
	flagArgs, _ := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "--limit": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	if *limit <= 0 {
		*limit = cfg.Git.GraphLimit
	}
	if *limit <= 0 {
		*limit = gitflow.DefaultGraphLimit
	}

	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	var graph gitflow.Graph
	query := url.Values{
		"project": {current.ProjectID},
		"limit":   {fmt.Sprint(*limit)},
	}
	if err := gitGet(cfg.Server.Port, "/api/v1/git/graph", query, &graph); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(graph)
	}

	fmt.Printf("%s · %d commits%s\n", current.Project, len(graph.Commits), moreSuffix(graph.HasMore))
	for _, commit := range graph.Commits {
		refs := ""
		if len(commit.Refs) > 0 {
			refs = " (" + strings.Join(commit.Refs, ", ") + ")"
		}
		fmt.Printf("%s● %s %s%s%s\n", strings.Repeat("  ", commit.Lane), shortHash(commit.Hash), commit.Subject, refs, signatureMarker(commit.Signature))
	}
	return nil
}

func cmdCompare(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("compare", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	file := flags.String("file", "", "limit the patch to one path")
	mode := flags.String("mode", "feature", "feature (merge base) or both")
	asJSON := flags.Bool("json", false, "print the structured comparison")
	flagArgs, positional := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "--file": true, "--mode": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) < 1 || len(positional) > 2 {
		return errors.New("compare requires BASE [HEAD]")
	}
	base := positional[0]
	head := ""
	if len(positional) == 2 {
		head = positional[1]
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}

	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	if head == "" {
		head = current.Branch
		if head == "" || head == "detached" {
			head = current.Head
		}
	}
	if head == "" {
		return errors.New("HEAD is detached and no commit is known; pass HEAD explicitly")
	}

	var compare gitflow.Compare
	query := url.Values{
		"project": {current.ProjectID},
		"base":    {base},
		"head":    {head},
		"mode":    {*mode},
	}
	if *file != "" {
		query.Set("file", *file)
	}
	if err := gitGet(cfg.Server.Port, "/api/v1/git/compare", query, &compare); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(compare)
	}

	modeLabel := "..."
	if compare.Mode == "both" {
		modeLabel = ".."
	}
	fmt.Printf("%s %s %s · ahead %d, behind %d", compare.Base.Name, modeLabel, compare.Head.Name, compare.Ahead, compare.Behind)
	if compare.MergeBase != "" {
		fmt.Printf(" · merge base %s", shortHash(compare.MergeBase))
	}
	if compare.Unrelated {
		fmt.Print(" · unrelated histories")
	}
	fmt.Println()

	if len(compare.Commits) == 0 {
		fmt.Println("no unique commits")
	} else {
		fmt.Printf("commits (%d):\n", len(compare.Commits))
		for _, commit := range compare.Commits {
			fmt.Printf("  %s %s%s%s\n", shortHash(commit.Hash), commit.Subject, refSuffix(commit.Refs), signatureMarker(commit.Signature))
		}
	}

	if len(compare.Files) == 0 {
		fmt.Println("no changed files")
	} else {
		fmt.Printf("files (%d):\n", len(compare.Files))
		for _, changed := range compare.Files {
			path := changed.Path
			if changed.OldPath != "" {
				path = changed.OldPath + " → " + changed.Path
			}
			fmt.Printf("  %s %s\n", changed.Status, path)
		}
	}
	if compare.Truncated {
		fmt.Println("(output truncated)")
	}
	if compare.Diff != "" {
		fmt.Println()
		fmt.Println(compare.Diff)
	}
	return nil
}

func cmdChanges(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("changes", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	asJSON := flags.Bool("json", false, "print the structured change list")
	flagArgs, positional := splitInterspersed(args, map[string]bool{"--config": true, "--port": true})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) > 1 {
		return errors.New("changes accepts at most one worktree path")
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	path := current.Path
	if len(positional) == 1 {
		absolute, err := filepath.Abs(positional[0])
		if err != nil {
			return err
		}
		path = absolute
	}

	var changes []gitflow.ChangeFile
	if err := gitGet(cfg.Server.Port, "/api/v1/git/changes", url.Values{"path": {path}}, &changes); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(changes)
	}
	printChanges(changes)
	return nil
}

func printChanges(changes []gitflow.ChangeFile) {
	if len(changes) == 0 {
		fmt.Println("no changes")
		return
	}
	var staged, unstaged, untracked []gitflow.ChangeFile
	for _, change := range changes {
		switch {
		case change.Untracked:
			untracked = append(untracked, change)
		default:
			if change.Staged {
				staged = append(staged, change)
			}
			if change.Unstaged {
				unstaged = append(unstaged, change)
			}
		}
	}
	printChangeSection("staged", staged)
	printChangeSection("unstaged", unstaged)
	printChangeSection("untracked", untracked)
}

func printChangeSection(title string, changes []gitflow.ChangeFile) {
	if len(changes) == 0 {
		return
	}
	fmt.Printf("%s (%d):\n", title, len(changes))
	for _, change := range changes {
		path := change.Path
		if change.OldPath != "" {
			path = change.OldPath + " → " + change.Path
		}
		fmt.Printf("  %s %s\n", change.Status, path)
	}
}

func cmdStage(args []string, defaultConfig string) error {
	return runChangeOperation("stage", args, defaultConfig)
}

func cmdUnstage(args []string, defaultConfig string) error {
	return runChangeOperation("unstage", args, defaultConfig)
}

func runChangeOperation(kind string, args []string, defaultConfig string) error {
	flags := flag.NewFlagSet(kind, flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	all := flags.Bool("all", false, "apply to every matching file")
	flagArgs, files := splitInterspersed(args, map[string]bool{"--config": true, "--port": true})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if *all && len(files) > 0 {
		return fmt.Errorf("%s accepts paths or --all, not both", kind)
	}
	if !*all && len(files) == 0 {
		return fmt.Errorf("%s requires paths or --all", kind)
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/"+kind, map[string]any{
		"path":  current.Path,
		"files": files,
		"all":   *all,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	fmt.Println(firstLine(finished.Output))
	return nil
}

func cmdCommit(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("commit", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	message := flags.String("m", "", "commit message")
	longMessage := flags.String("message", "", "commit message")
	amend := flags.Bool("amend", false, "rewrite the last commit")
	allowPublished := flags.Bool("allow-published", false, "allow amending a published commit")
	sign := flags.Bool("sign", false, "sign the amended commit even when commit.gpgSign is false")
	asJSON := flags.Bool("json", false, "print the finished operation")
	flagArgs, positional := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "-m": true, "--message": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) > 0 {
		return errors.New("commit accepts no positional arguments")
	}
	if *message == "" {
		*message = *longMessage
	}
	if strings.TrimSpace(*message) == "" {
		return errors.New("commit requires -m MESSAGE")
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	endpoint := "/api/v1/git/commit"
	body := map[string]any{
		"path":    current.Path,
		"message": *message,
	}
	if *amend {
		endpoint = "/api/v1/git/amend"
		body["allowPublished"] = *allowPublished
		body["sign"] = *sign
	}
	operation, err := startGitOperation(cfg.Server.Port, endpoint, body)
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	if finished.Commit != "" {
		subject := firstLine(finished.Message)
		if subject == "" {
			subject = firstLine(finished.Output)
		}
		verb := "committed"
		if *amend {
			verb = "amended"
		}
		fmt.Printf("%s %s %s\n", verb, shortHash(finished.Commit), subject)
		return nil
	}
	if finished.Error != "" {
		return errors.New(finished.Error)
	}
	fmt.Println(firstLine(finished.Output))
	return nil
}

func startGitOperation(port int, path string, body any) (gitflow.Operation, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return gitflow.Operation{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	endpoint := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return gitflow.Operation{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	if err != nil {
		return gitflow.Operation{}, fmt.Errorf("tachograph is not running: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return gitflow.Operation{}, fmt.Errorf("read %s response: %w", path, err)
	}
	if response.StatusCode != http.StatusAccepted && response.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			return gitflow.Operation{}, errors.New(failure.Error)
		}
		return gitflow.Operation{}, fmt.Errorf("request returned %s: %s", response.Status, strings.TrimSpace(string(data)))
	}
	var result struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return gitflow.Operation{}, fmt.Errorf("decode %s response: %w", path, err)
	}
	return result.Operation, nil
}

func waitGitOperation(port int, id string) (gitflow.Operation, error) {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		var status struct {
			Operations []gitflow.Operation `json:"operations"`
		}
		if err := gitGet(port, "/api/v1/status", nil, &status); err != nil {
			return gitflow.Operation{}, err
		}
		for _, operation := range status.Operations {
			if operation.ID != id {
				continue
			}
			switch operation.State {
			case gitflow.OperationSucceeded:
				return operation, nil
			case gitflow.OperationFailed, gitflow.OperationRejected,
				gitflow.OperationConflicted, gitflow.OperationCancelled:
				message := failureMessage(port, operation)
				if message == "" {
					message = operation.State
				}
				return gitflow.Operation{}, errors.New(message)
			}
		}
		if time.Now().After(deadline) {
			return gitflow.Operation{}, errors.New("timed out waiting for the Git operation")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func failureMessage(port int, operation gitflow.Operation) string {
	// The status document only carries a bounded preview. Ask for the full
	// output so a failed command reports the complete hook or Git message.
	var detail gitflow.OperationOutput
	if err := gitGet(port, "/api/v1/git/operations/output", url.Values{"id": {operation.ID}}, &detail); err == nil {
		return strings.TrimSpace(detail.Output)
	}
	return strings.TrimSpace(operation.Output)
}

func firstLine(value string) string {
	value = strings.TrimSpace(value)
	if index := strings.IndexByte(value, '\n'); index >= 0 {
		value = value[:index]
	}
	return value
}

func cmdSquash(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("squash", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	message := flags.String("m", "", "squash commit message")
	longMessage := flags.String("message", "", "squash commit message")
	into := flags.String("into", "", "target worktree path")
	previewOnly := flags.Bool("preview", false, "show the squash plan without changing anything")
	abort := flags.Bool("abort", false, "abort a pending squash")
	allowUnrelated := flags.Bool("allow-unrelated", false, "allow unrelated histories")
	asJSON := flags.Bool("json", false, "print the structured result")
	flagArgs, positional := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "-m": true, "--message": true, "--into": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if *message == "" {
		*message = *longMessage
	}
	if *abort && len(positional) > 0 {
		return errors.New("squash --abort accepts no source")
	}
	if !*abort && len(positional) != 1 {
		return errors.New("squash requires exactly one SOURCE branch")
	}
	if *previewOnly && *abort {
		return errors.New("squash --preview and --abort cannot be combined")
	}
	if !*previewOnly && !*abort && strings.TrimSpace(*message) == "" {
		return errors.New("squash requires -m MESSAGE")
	}

	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	target := current.MainWorktree
	if target == "" {
		target = current.Path
	}
	if strings.TrimSpace(*into) != "" {
		absolute, err := filepath.Abs(*into)
		if err != nil {
			return err
		}
		target = absolute
	}

	if *abort {
		operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/squash/abort", map[string]any{"path": target})
		if err != nil {
			return err
		}
		finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(finished)
		}
		fmt.Println(firstLine(finished.Output))
		return nil
	}

	source := positional[0]
	if *previewOnly {
		var preview gitflow.SquashPreview
		if err := gitGet(cfg.Server.Port, "/api/v1/git/squash", url.Values{"path": {target}, "source": {source}}, &preview); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(preview)
		}
		printSquashPreview(preview)
		return nil
	}

	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/squash", map[string]any{
		"path":           target,
		"source":         source,
		"message":        *message,
		"allowUnrelated": *allowUnrelated,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	if finished.Commit != "" {
		fmt.Printf("squashed %s %s\n", shortHash(finished.Commit), firstLine(finished.Message))
		if finished.Checkpoint != "" {
			fmt.Printf("checkpoint %s\n", shortHash(finished.Checkpoint))
		}
		return nil
	}
	fmt.Println(firstLine(finished.Output))
	return nil
}

func cmdTag(args []string, defaultConfig string) error {
	if len(args) > 0 && args[0] == "push" {
		return cmdTagPush(args[1:], defaultConfig)
	}
	flags := flag.NewFlagSet("tag", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	message := flags.String("m", "", "tag message")
	longMessage := flags.String("message", "", "tag message")
	annotated := flags.Bool("annotated", false, "create an annotated tag (requires -m)")
	push := flags.Bool("push", false, "push the tag after creating it")
	remote := flags.String("remote", "", "remote name for --push")
	asJSON := flags.Bool("json", false, "print the finished operation")
	flagArgs, positional := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "-m": true, "--message": true, "--remote": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if *message == "" {
		*message = *longMessage
	}
	if len(positional) < 1 || len(positional) > 2 {
		return errors.New("tag requires NAME [REF]")
	}
	if *annotated && strings.TrimSpace(*message) == "" {
		return errors.New("an annotated tag requires -m MESSAGE")
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	ref := "HEAD"
	if len(positional) == 2 {
		ref = positional[1]
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/tag", map[string]any{
		"path":      current.Path,
		"name":      positional[0],
		"ref":       ref,
		"message":   *message,
		"annotated": *annotated,
		"push":      *push,
		"remote":    *remote,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	fmt.Println(strings.TrimSpace(finished.Output))
	return nil
}

func cmdTagPush(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("tag push", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	remote := flags.String("remote", "", "remote name")
	asJSON := flags.Bool("json", false, "print the finished operation")
	flagArgs, positional := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "--remote": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) != 1 {
		return errors.New("tag push requires exactly one tag name")
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/tag/push", map[string]any{
		"path":   current.Path,
		"name":   positional[0],
		"remote": *remote,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	fmt.Println(strings.TrimSpace(finished.Output))
	return nil
}

func cmdMerge(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("merge", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	message := flags.String("m", "", "merge commit message")
	longMessage := flags.String("message", "", "merge commit message")
	into := flags.String("into", "", "target worktree path")
	mode := flags.String("mode", gitflow.MergeModeSquash, "squash, merge or ff-only")
	previewOnly := flags.Bool("preview", false, "show the merge plan without changing anything")
	abort := flags.Bool("abort", false, "abort a pending merge or squash")
	allowUnrelated := flags.Bool("allow-unrelated", false, "allow unrelated histories")
	asJSON := flags.Bool("json", false, "print the structured result")
	flagArgs, positional := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "-m": true, "--message": true,
		"--into": true, "--mode": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if *message == "" {
		*message = *longMessage
	}
	if *abort && len(positional) > 0 {
		return errors.New("merge --abort accepts no source")
	}
	if !*abort && len(positional) != 1 {
		return errors.New("merge requires exactly one SOURCE branch")
	}
	if *previewOnly && *abort {
		return errors.New("merge --preview and --abort cannot be combined")
	}
	switch *mode {
	case gitflow.MergeModeSquash, gitflow.MergeModeCommit, gitflow.MergeModeFastForward:
	default:
		return errors.New("merge --mode must be squash, merge or ff-only")
	}
	if !*previewOnly && !*abort && *mode != gitflow.MergeModeFastForward && strings.TrimSpace(*message) == "" {
		return errors.New("merge requires -m MESSAGE unless --mode ff-only")
	}

	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	target := current.MainWorktree
	if target == "" {
		target = current.Path
	}
	if strings.TrimSpace(*into) != "" {
		absolute, err := filepath.Abs(*into)
		if err != nil {
			return err
		}
		target = absolute
	}

	if *abort {
		operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/merge/abort", map[string]any{"path": target})
		if err != nil {
			return err
		}
		finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(finished)
		}
		fmt.Println(firstLine(finished.Output))
		return nil
	}

	source := positional[0]
	if *previewOnly {
		var preview gitflow.SquashPreview
		if err := gitGet(cfg.Server.Port, "/api/v1/git/merge", url.Values{"path": {target}, "source": {source}}, &preview); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(preview)
		}
		printSquashPreview(preview)
		return nil
	}

	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/merge", map[string]any{
		"path":           target,
		"source":         source,
		"mode":           *mode,
		"message":        *message,
		"allowUnrelated": *allowUnrelated,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	if finished.Commit != "" {
		verb := "merged"
		switch *mode {
		case gitflow.MergeModeSquash:
			verb = "squashed"
		case gitflow.MergeModeFastForward:
			verb = "fast-forwarded"
		}
		fmt.Printf("%s %s %s\n", verb, shortHash(finished.Commit), firstLine(finished.Message))
		if finished.Checkpoint != "" {
			fmt.Printf("checkpoint %s\n", shortHash(finished.Checkpoint))
		}
		return nil
	}
	fmt.Println(firstLine(finished.Output))
	return nil
}

func printSquashPreview(preview gitflow.SquashPreview) {
	fmt.Printf("squash %s → %s · %d commits, behind %d\n", preview.Source, preview.Target, preview.Ahead, preview.Behind)
	if preview.Unrelated {
		fmt.Println("unrelated histories (requires --allow-unrelated)")
	}
	if preview.CanFastForward {
		fmt.Println("fast-forward possible")
	}
	if !preview.Clean {
		fmt.Println("target has uncommitted changes")
	}
	for _, commit := range preview.Commits {
		fmt.Printf("  %s %s\n", shortHash(commit.Hash), commit.Subject)
	}
	if preview.Truncated {
		fmt.Println("(commit list truncated)")
	}
	if strings.TrimSpace(preview.SuggestedMessage) != "" {
		fmt.Println()
		fmt.Println(preview.SuggestedMessage)
	}
}

func cmdCombine(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("combine", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	message := flags.String("m", "", "combined commit message")
	longMessage := flags.String("message", "", "combined commit message")
	previewOnly := flags.Bool("preview", false, "show the rewrite plan without changing anything")
	allowPublished := flags.Bool("allow-published", false, "rewrite commits that exist upstream")
	asJSON := flags.Bool("json", false, "print the structured result")
	flagArgs, hashes := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "-m": true, "--message": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if *message == "" {
		*message = *longMessage
	}
	if len(hashes) < 2 {
		return errors.New("combine requires at least two commit hashes")
	}
	if !*previewOnly && strings.TrimSpace(*message) == "" {
		return errors.New("combine requires -m MESSAGE")
	}

	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}

	if *previewOnly {
		query := url.Values{"path": {current.Path}, "commit": hashes}
		var preview gitflow.CombinePreview
		if err := gitGet(cfg.Server.Port, "/api/v1/git/combine", query, &preview); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(preview)
		}
		printCombinePreview(preview)
		return nil
	}

	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/combine", map[string]any{
		"path":           current.Path,
		"commits":        hashes,
		"message":        *message,
		"allowPublished": *allowPublished,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	if finished.Commit != "" {
		fmt.Printf("combined %s %s\n", shortHash(finished.Commit), firstLine(finished.Message))
		if finished.Checkpoint != "" {
			fmt.Printf("checkpoint %s\n", shortHash(finished.Checkpoint))
		}
		return nil
	}
	fmt.Println(firstLine(finished.Output))
	return nil
}

func printCombinePreview(preview gitflow.CombinePreview) {
	fmt.Printf("combine %d commits on %s · tip %s\n", len(preview.Commits), preview.Branch, shortHash(preview.Head))
	if preview.Published {
		fmt.Println("published commits (requires --allow-published)")
	}
	if !preview.Clean {
		fmt.Println("worktree has uncommitted changes")
	}
	for _, commit := range preview.Commits {
		fmt.Printf("  %s %s\n", shortHash(commit.Hash), commit.Subject)
	}
	if strings.TrimSpace(preview.SuggestedMessage) != "" {
		fmt.Println()
		fmt.Println(preview.SuggestedMessage)
	}
}

func cmdFetch(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("fetch", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	asJSON := flags.Bool("json", false, "print the finished operation")
	flagArgs, positional := splitInterspersed(args, map[string]bool{"--config": true, "--port": true})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) > 0 {
		return errors.New("fetch accepts no positional arguments")
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/fetch", map[string]any{
		"path": current.Path,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	fmt.Println(firstLine(finished.Output))
	printSyncDetails(finished)
	return nil
}

func cmdPull(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("pull", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	asJSON := flags.Bool("json", false, "print the finished operation")
	flagArgs, positional := splitInterspersed(args, map[string]bool{"--config": true, "--port": true})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) > 0 {
		return errors.New("pull accepts no positional arguments")
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/pull", map[string]any{
		"path":     current.Path,
		"strategy": "ff-only",
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	fmt.Println(firstLine(finished.Output))
	printSyncDetails(finished)
	return nil
}

func cmdPush(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("push", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	publish := flags.Bool("set-upstream", false, "publish the branch and set its upstream")
	remote := flags.String("remote", "", "remote name; defaults to the branch upstream")
	asJSON := flags.Bool("json", false, "print the finished operation")
	flagArgs, positional := splitInterspersed(args, map[string]bool{
		"--config": true, "--port": true, "--remote": true,
	})
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) > 0 {
		return errors.New("push accepts no positional arguments")
	}
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/push", map[string]any{
		"path":    current.Path,
		"publish": *publish,
		"remote":  *remote,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(finished)
	}
	fmt.Println(firstLine(finished.Output))
	printSyncDetails(finished)
	return nil
}

func printSyncDetails(operation gitflow.Operation) {
	if len(operation.RemovedRefs) > 0 {
		for _, ref := range operation.RemovedRefs {
			fmt.Printf("removed %s\n", ref)
		}
	}
	if operation.Branch != "" || operation.Upstream != "" {
		parts := []string{}
		if operation.Branch != "" {
			parts = append(parts, operation.Branch)
		}
		if operation.Upstream != "" {
			parts = append(parts, "→ "+operation.Upstream)
		}
		if operation.Ahead > 0 || operation.Behind > 0 {
			parts = append(parts, fmt.Sprintf("↑%d ↓%d", operation.Ahead, operation.Behind))
		}
		fmt.Println(strings.Join(parts, " "))
	}
	if operation.Checkpoint != "" {
		fmt.Printf("checkpoint %s\n", shortHash(operation.Checkpoint))
	}
}

func shortHash(hash string) string {
	if len(hash) > 10 {
		return hash[:10]
	}
	return hash
}

func refSuffix(refs []string) string {
	if len(refs) == 0 {
		return ""
	}
	return " (" + strings.Join(refs, ", ") + ")"
}

func moreSuffix(more bool) string {
	if more {
		return " (more available)"
	}
	return ""
}

// signatureMarker keeps the textual CLI honest about signed commits without
// spelling out Git's single-letter codes.
func signatureMarker(status string) string {
	switch status {
	case "":
		return ""
	case "G", "U":
		return " [signed]"
	case "X", "Y", "E":
		return " [signed, unverified]"
	case "B", "R":
		return " [BAD signature]"
	default:
		return " [signature]"
	}
}
