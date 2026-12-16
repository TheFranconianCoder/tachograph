package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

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

func runGraph(opts graphOptions) error {
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	if opts.limit <= 0 {
		opts.limit = cfg.Git.GraphLimit
	}
	if opts.limit <= 0 {
		opts.limit = gitflow.DefaultGraphLimit
	}

	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	var graph gitflow.Graph
	query := url.Values{
		"project": {current.ProjectID},
		"limit":   {fmt.Sprint(opts.limit)},
	}
	if err := gitGet(cfg.Server.Port, "/api/v1/git/graph", query, &graph); err != nil {
		return err
	}
	if opts.asJSON {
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

func runCompare(opts compareOptions, positional []string) error {
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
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
		"mode":    {opts.mode},
	}
	if opts.file != "" {
		query.Set("file", opts.file)
	}
	if err := gitGet(cfg.Server.Port, "/api/v1/git/compare", query, &compare); err != nil {
		return err
	}
	if opts.asJSON {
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

func runChanges(opts changesOptions, positional []string) error {
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	if len(positional) > 1 {
		return errors.New("changes accepts at most one worktree path")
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
	if opts.asJSON {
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

func runChangeOperation(kind string, opts changeOptions, files []string) error {
	if opts.all && len(files) > 0 {
		return fmt.Errorf("%s accepts paths or --all, not both", kind)
	}
	if !opts.all && len(files) == 0 {
		return fmt.Errorf("%s requires paths or --all", kind)
	}
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/"+kind, map[string]any{
		"path":  current.Path,
		"files": files,
		"all":   opts.all,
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

func runCommit(opts commitOptions) error {
	if strings.TrimSpace(opts.message) == "" {
		return errors.New("commit requires -m MESSAGE")
	}
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	endpoint := "/api/v1/git/commit"
	body := map[string]any{
		"path":    current.Path,
		"message": opts.message,
	}
	if opts.amend {
		endpoint = "/api/v1/git/amend"
		body["allowPublished"] = opts.allowPublished
		body["sign"] = opts.sign
	}
	operation, err := startGitOperation(cfg.Server.Port, endpoint, body)
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if opts.asJSON {
		return printJSON(finished)
	}
	if finished.Commit != "" {
		subject := firstLine(finished.Message)
		if subject == "" {
			subject = firstLine(finished.Output)
		}
		verb := "committed"
		if opts.amend {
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

func runSquash(opts squashOptions, positional []string) error {
	if opts.abort && len(positional) > 0 {
		return errors.New("squash --abort accepts no source")
	}
	if !opts.abort && len(positional) != 1 {
		return errors.New("squash requires exactly one SOURCE branch")
	}
	if opts.preview && opts.abort {
		return errors.New("squash --preview and --abort cannot be combined")
	}
	if !opts.preview && !opts.abort && strings.TrimSpace(opts.message) == "" {
		return errors.New("squash requires -m MESSAGE")
	}

	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	target := current.MainWorktree
	if target == "" {
		target = current.Path
	}
	if strings.TrimSpace(opts.into) != "" {
		absolute, err := filepath.Abs(opts.into)
		if err != nil {
			return err
		}
		target = absolute
	}

	if opts.abort {
		operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/squash/abort", map[string]any{"path": target})
		if err != nil {
			return err
		}
		finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
		if err != nil {
			return err
		}
		if opts.asJSON {
			return printJSON(finished)
		}
		fmt.Println(firstLine(finished.Output))
		return nil
	}

	source := positional[0]
	if opts.preview {
		var preview gitflow.SquashPreview
		if err := gitGet(cfg.Server.Port, "/api/v1/git/squash", url.Values{"path": {target}, "source": {source}}, &preview); err != nil {
			return err
		}
		if opts.asJSON {
			return printJSON(preview)
		}
		printSquashPreview(preview)
		return nil
	}

	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/squash", map[string]any{
		"path":           target,
		"source":         source,
		"message":        opts.message,
		"allowUnrelated": opts.allowUnrelated,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if opts.asJSON {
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

func runTag(opts tagOptions, positional []string) error {
	if len(positional) < 1 || len(positional) > 2 {
		return errors.New("tag requires NAME [REF]")
	}
	if opts.annotated && strings.TrimSpace(opts.message) == "" {
		return errors.New("an annotated tag requires -m MESSAGE")
	}
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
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
		"message":   opts.message,
		"annotated": opts.annotated,
		"push":      opts.push,
		"remote":    opts.remote,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if opts.asJSON {
		return printJSON(finished)
	}
	fmt.Println(strings.TrimSpace(finished.Output))
	return nil
}

func runTagPush(opts tagPushOptions, positional []string) error {
	if len(positional) != 1 {
		return errors.New("tag push requires exactly one tag name")
	}
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/tag/push", map[string]any{
		"path":   current.Path,
		"name":   positional[0],
		"remote": opts.remote,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if opts.asJSON {
		return printJSON(finished)
	}
	fmt.Println(strings.TrimSpace(finished.Output))
	return nil
}

func runMerge(opts mergeOptions, positional []string) error {
	if opts.abort && len(positional) > 0 {
		return errors.New("merge --abort accepts no source")
	}
	if !opts.abort && len(positional) != 1 {
		return errors.New("merge requires exactly one SOURCE branch")
	}
	if opts.preview && opts.abort {
		return errors.New("merge --preview and --abort cannot be combined")
	}
	switch opts.mode {
	case gitflow.MergeModeSquash, gitflow.MergeModeCommit, gitflow.MergeModeFastForward:
	default:
		return errors.New("merge --mode must be squash, merge or ff-only")
	}
	if !opts.preview && !opts.abort && opts.mode != gitflow.MergeModeFastForward && strings.TrimSpace(opts.message) == "" {
		return errors.New("merge requires -m MESSAGE unless --mode ff-only")
	}

	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	target := current.MainWorktree
	if target == "" {
		target = current.Path
	}
	if strings.TrimSpace(opts.into) != "" {
		absolute, err := filepath.Abs(opts.into)
		if err != nil {
			return err
		}
		target = absolute
	}

	if opts.abort {
		operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/merge/abort", map[string]any{"path": target})
		if err != nil {
			return err
		}
		finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
		if err != nil {
			return err
		}
		if opts.asJSON {
			return printJSON(finished)
		}
		fmt.Println(firstLine(finished.Output))
		return nil
	}

	source := positional[0]
	if opts.preview {
		var preview gitflow.SquashPreview
		if err := gitGet(cfg.Server.Port, "/api/v1/git/merge", url.Values{"path": {target}, "source": {source}}, &preview); err != nil {
			return err
		}
		if opts.asJSON {
			return printJSON(preview)
		}
		printSquashPreview(preview)
		return nil
	}

	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/merge", map[string]any{
		"path":           target,
		"source":         source,
		"mode":           opts.mode,
		"message":        opts.message,
		"allowUnrelated": opts.allowUnrelated,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if opts.asJSON {
		return printJSON(finished)
	}
	if finished.Commit != "" {
		verb := "merged"
		switch opts.mode {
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

func runCombine(opts combineOptions, hashes []string) error {
	if len(hashes) < 2 {
		return errors.New("combine requires at least two commit hashes")
	}
	if !opts.preview && strings.TrimSpace(opts.message) == "" {
		return errors.New("combine requires -m MESSAGE")
	}

	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}

	if opts.preview {
		query := url.Values{"path": {current.Path}, "commit": hashes}
		var preview gitflow.CombinePreview
		if err := gitGet(cfg.Server.Port, "/api/v1/git/combine", query, &preview); err != nil {
			return err
		}
		if opts.asJSON {
			return printJSON(preview)
		}
		printCombinePreview(preview)
		return nil
	}

	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/combine", map[string]any{
		"path":           current.Path,
		"commits":        hashes,
		"message":        opts.message,
		"allowPublished": opts.allowPublished,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if opts.asJSON {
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

func runFetch(opts syncOptions) error {
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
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
	if opts.asJSON {
		return printJSON(finished)
	}
	fmt.Println(firstLine(finished.Output))
	printSyncDetails(finished)
	return nil
}

func runPull(opts syncOptions) error {
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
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
	if opts.asJSON {
		return printJSON(finished)
	}
	fmt.Println(firstLine(finished.Output))
	printSyncDetails(finished)
	return nil
}

func runPush(opts pushOptions) error {
	cfg, err := loadCLIConfig(configPath, opts.port)
	if err != nil {
		return err
	}
	current, err := currentProject(cfg.Server.Port)
	if err != nil {
		return err
	}
	operation, err := startGitOperation(cfg.Server.Port, "/api/v1/git/push", map[string]any{
		"path":    current.Path,
		"publish": opts.setUpstream,
		"remote":  opts.remote,
	})
	if err != nil {
		return err
	}
	finished, err := waitGitOperation(cfg.Server.Port, operation.ID)
	if err != nil {
		return err
	}
	if opts.asJSON {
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
