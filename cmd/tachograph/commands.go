package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/TheFranconianCoder/tachograph/internal/app"
	"github.com/TheFranconianCoder/tachograph/internal/gitflow"
	"github.com/TheFranconianCoder/tachograph/internal/portier"
	"github.com/TheFranconianCoder/tachograph/internal/version"
)

var (
	configPath    string
	configPathErr error
)

func newRootCmd() *cobra.Command {
	path, err := app.ConfigPath()
	configPath = path
	configPathErr = err

	root := &cobra.Command{
		Use:   "tachograph",
		Short: "Local history recorder for every worktree",
		Long: `Tachograph records the states between commits in a separate history repository per worktree.
Launching it (or app) starts the tray and the local service; the other verbs are clients of the running instance.`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
	}
	opts := appOptions{}
	addAppFlags(root, &opts)
	var showVersion bool
	root.Flags().BoolVar(&showVersion, "version", false, "print the version and exit")
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if showVersion {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version.Full())
			return err
		}
		return runApp(opts, configPath)
	}
	root.PersistentFlags().StringVar(&configPath, "config", configPath, "config file")

	root.AddCommand(
		appCmd(),
		openCmd(),
		statusCmd(),
		installCmd(),
		uninstallCmd(),
		restartCmd(),
		applyCmd(),
		historyCmd(),
		shellCmd(),
		graphCmd(),
		compareCmd(),
		changesCmd(),
		stageCmd(),
		unstageCmd(),
		commitCmd(),
		squashCmd(),
		mergeCmd(),
		tagCmd(),
		combineCmd(),
		fetchCmd(),
		pullCmd(),
		pushCmd(),
		versionCmd(),
	)
	return root
}

func normalizeFlags(args []string) []string {
	out := make([]string, len(args))
	copy(out, args)
	for i := range out {
		arg := out[i]
		if arg == "--" {
			break
		}
		if len(arg) > 2 && arg[0] == '-' && arg[1] != '-' && isASCIILetter(arg[1]) {
			if arg[1] == 'm' && arg[2] == '=' {
				continue
			}
			out[i] = "-" + arg
		}
	}
	return out
}

func isASCIILetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version.Full())
			return err
		},
	}
}

type appOptions struct {
	headless bool
	noOpen   bool
	socket   string
	debug    bool
	port     int
}

func addAppFlags(cmd *cobra.Command, opts *appOptions) {
	f := cmd.Flags()
	f.BoolVar(&opts.headless, "headless", false, "run without a tray icon")
	f.BoolVar(&opts.noOpen, "no-open", false, "do not open the UI")
	f.StringVar(&opts.socket, "socket", "", "listen on a Unix socket (Portier mode)")
	f.BoolVar(&opts.debug, "debug", false, "log writing git commands and verbose diagnostics")
	f.IntVar(&opts.port, "port", 0, "override the configured port")
}

func appCmd() *cobra.Command {
	opts := appOptions{}
	cmd := &cobra.Command{
		Use:     "app",
		Aliases: []string{"serve"},
		Short:   "Start the desktop app",
		Args:    cobra.NoArgs,
	}
	addAppFlags(cmd, &opts)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runApp(opts, configPath)
	}
	return cmd
}

func clientPortFlag(cmd *cobra.Command, port *int) {
	cmd.Flags().IntVar(port, "port", 0, "override the configured port")
}

func openCmd() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "open",
		Short: "Open the running UI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runOpen(configPath, port)
		},
	}
	clientPortFlag(cmd, &port)
	return cmd
}

func statusCmd() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Print the status report",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(configPath, port)
		},
	}
	clientPortFlag(cmd, &port)
	return cmd
}

type installOptions struct {
	name     string
	mode     string
	mise     bool
	miseTool string
	miseDir  string
	miseBin  string
	noOpen   bool
}

func installCmd() *cobra.Command {
	opts := installOptions{}
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Register with Portier (requires portier)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInstall(opts, configPath)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.name, "name", "tachograph", "portier registration name")
	f.StringVar(&opts.mode, "mode", portier.DefaultMode, "lazy or eager")
	f.BoolVar(&opts.mise, "mise", false, "run through mise exec")
	f.StringVar(&opts.miseTool, "mise-tool", "", "mise tool/executable name")
	f.StringVar(&opts.miseDir, "mise-dir", "", "mise config directory")
	f.StringVar(&opts.miseBin, "mise-bin", "", "mise binary")
	f.BoolVar(&opts.noOpen, "no-open", false, "do not open the URL after registration")
	return cmd
}

func uninstallCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the Portier registration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUninstall(name, configPath)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "portier registration name (default: stored or tachograph)")
	return cmd
}

func restartCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "restart",
		Short: "Restart the Portier-managed instance",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRestart(name, configPath)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "portier registration name (default: stored or tachograph)")
	return cmd
}

func applyCmd() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Distribute copy rules from the root to its child worktrees",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runApply(configPath, port)
		},
	}
	clientPortFlag(cmd, &port)
	return cmd
}

func historyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Recorder core: create or snapshot a worktree's history store",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return errors.New("history requires a subcommand")
		},
	}
	cmd.AddCommand(historyCommand("init"), historyCommand("snapshot"))
	return cmd
}

type historyOptions struct {
	dataDir string
	debug   bool
}

func historyCommand(name string) *cobra.Command {
	opts := historyOptions{}
	short := "Create or reuse a worktree's history store"
	if name == "snapshot" {
		short = "Snapshot a worktree"
	}
	cmd := &cobra.Command{
		Use:   name + " [PATH]",
		Short: short,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) == 1 {
				path = args[0]
			}
			return runHistory(name, opts, path, configPath)
		},
	}
	cmd.Flags().StringVar(&opts.dataDir, "data-dir", "", "history root (default: from config or XDG data directory)")
	cmd.Flags().BoolVar(&opts.debug, "debug", false, "log writing git commands")
	return cmd
}

func shellCmd() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "shell [WORKTREE]",
		Short: "Open a shell in a child worktree",
		Long:  "Run shell from the root worktree. WORKTREE matches a path, project/worktree, directory name or branch; without it, an interactive picker opens.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runShell(configPath, port, args)
		},
	}
	clientPortFlag(cmd, &port)
	return cmd
}

type graphOptions struct {
	port   int
	limit  int
	asJSON bool
}

func graphCmd() *cobra.Command {
	opts := graphOptions{}
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Print the project commit graph (all refs)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGraph(opts)
		},
	}
	f := cmd.Flags()
	clientPortFlag(cmd, &opts.port)
	f.IntVar(&opts.limit, "limit", 0, "commit window; defaults to git.graphLimit")
	f.BoolVar(&opts.asJSON, "json", false, "print the structured graph")
	return cmd
}

type compareOptions struct {
	port   int
	file   string
	mode   string
	asJSON bool
}

func compareCmd() *cobra.Command {
	opts := compareOptions{}
	cmd := &cobra.Command{
		Use:   "compare BASE [HEAD]",
		Short: "Compare two refs in the current project",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCompare(opts, args)
		},
	}
	f := cmd.Flags()
	clientPortFlag(cmd, &opts.port)
	f.StringVar(&opts.file, "file", "", "limit the patch to one path")
	f.StringVar(&opts.mode, "mode", "feature", "feature (merge base) or both")
	f.BoolVar(&opts.asJSON, "json", false, "print the structured comparison")
	return cmd
}

type changesOptions struct {
	port   int
	asJSON bool
}

func changesCmd() *cobra.Command {
	opts := changesOptions{}
	cmd := &cobra.Command{
		Use:   "changes [PATH]",
		Short: "List staged, unstaged and untracked files",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChanges(opts, args)
		},
	}
	clientPortFlag(cmd, &opts.port)
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "print the structured change list")
	return cmd
}

type changeOptions struct {
	port int
	all  bool
}

func stageCmd() *cobra.Command {
	return changeOperationCmd("stage")
}

func unstageCmd() *cobra.Command {
	return changeOperationCmd("unstage")
}

func changeOperationCmd(kind string) *cobra.Command {
	opts := changeOptions{}
	cmd := &cobra.Command{
		Use:   kind + " PATH...",
		Short: "Stage files in the current worktree",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChangeOperation(kind, opts, args)
		},
	}
	if kind == "unstage" {
		cmd.Short = "Unstage files in the current worktree"
	}
	clientPortFlag(cmd, &opts.port)
	cmd.Flags().BoolVar(&opts.all, "all", false, "apply to every matching file")
	return cmd
}

type commitOptions struct {
	port           int
	message        string
	amend          bool
	allowPublished bool
	sign           bool
	asJSON         bool
}

func commitCmd() *cobra.Command {
	opts := commitOptions{}
	cmd := &cobra.Command{
		Use:   "commit -m MESSAGE",
		Short: "Commit or amend the staged changes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCommit(opts)
		},
	}
	f := cmd.Flags()
	clientPortFlag(cmd, &opts.port)
	f.StringVarP(&opts.message, "message", "m", "", "commit message")
	f.BoolVar(&opts.amend, "amend", false, "rewrite the last commit")
	f.BoolVar(&opts.allowPublished, "allow-published", false, "allow amending a published commit")
	f.BoolVar(&opts.sign, "sign", false, "sign the amended commit even when commit.gpgSign is false")
	f.BoolVar(&opts.asJSON, "json", false, "print the finished operation")
	return cmd
}

type squashOptions struct {
	port           int
	message        string
	into           string
	preview        bool
	abort          bool
	allowUnrelated bool
	asJSON         bool
}

func squashCmd() *cobra.Command {
	opts := squashOptions{}
	cmd := &cobra.Command{
		Use:   "squash SOURCE -m MESSAGE",
		Short: "Squash a source branch into the target",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSquash(opts, args)
		},
	}
	f := cmd.Flags()
	clientPortFlag(cmd, &opts.port)
	f.StringVarP(&opts.message, "message", "m", "", "squash commit message")
	f.StringVar(&opts.into, "into", "", "target worktree path")
	f.BoolVar(&opts.preview, "preview", false, "show the squash plan without changing anything")
	f.BoolVar(&opts.abort, "abort", false, "abort a pending squash")
	f.BoolVar(&opts.allowUnrelated, "allow-unrelated", false, "allow unrelated histories")
	f.BoolVar(&opts.asJSON, "json", false, "print the structured result")
	return cmd
}

type mergeOptions struct {
	port           int
	message        string
	into           string
	mode           string
	preview        bool
	abort          bool
	allowUnrelated bool
	asJSON         bool
}

func mergeCmd() *cobra.Command {
	opts := mergeOptions{}
	cmd := &cobra.Command{
		Use:   "merge SOURCE -m MESSAGE",
		Short: "Merge a source branch into the target",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMerge(opts, args)
		},
	}
	f := cmd.Flags()
	clientPortFlag(cmd, &opts.port)
	f.StringVarP(&opts.message, "message", "m", "", "merge commit message")
	f.StringVar(&opts.into, "into", "", "target worktree path")
	f.StringVar(&opts.mode, "mode", gitflow.MergeModeSquash, "squash, merge or ff-only")
	f.BoolVar(&opts.preview, "preview", false, "show the merge plan without changing anything")
	f.BoolVar(&opts.abort, "abort", false, "abort a pending merge or squash")
	f.BoolVar(&opts.allowUnrelated, "allow-unrelated", false, "allow unrelated histories")
	f.BoolVar(&opts.asJSON, "json", false, "print the structured result")
	return cmd
}

type tagOptions struct {
	port      int
	message   string
	annotated bool
	push      bool
	remote    string
	asJSON    bool
}

func tagCmd() *cobra.Command {
	opts := tagOptions{}
	cmd := &cobra.Command{
		Use:   "tag NAME [REF]",
		Short: "Create a tag, optionally push it",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTag(opts, args)
		},
	}
	f := cmd.Flags()
	clientPortFlag(cmd, &opts.port)
	f.StringVarP(&opts.message, "message", "m", "", "tag message")
	f.BoolVar(&opts.annotated, "annotated", false, "create an annotated tag (requires -m)")
	f.BoolVar(&opts.push, "push", false, "push the tag after creating it")
	f.StringVar(&opts.remote, "remote", "", "remote name for --push")
	f.BoolVar(&opts.asJSON, "json", false, "print the finished operation")

	pushOpts := tagPushOptions{}
	push := &cobra.Command{
		Use:   "push NAME",
		Short: "Push an existing tag",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTagPush(pushOpts, args)
		},
	}
	clientPortFlag(push, &pushOpts.port)
	push.Flags().StringVar(&pushOpts.remote, "remote", "", "remote name")
	push.Flags().BoolVar(&pushOpts.asJSON, "json", false, "print the finished operation")
	cmd.AddCommand(push)
	return cmd
}

type tagPushOptions struct {
	port   int
	remote string
	asJSON bool
}

func combineCmd() *cobra.Command {
	opts := combineOptions{}
	cmd := &cobra.Command{
		Use:   "combine HASH... -m MESSAGE",
		Short: "Combine tip commits into one",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCombine(opts, args)
		},
	}
	f := cmd.Flags()
	clientPortFlag(cmd, &opts.port)
	f.StringVarP(&opts.message, "message", "m", "", "combined commit message")
	f.BoolVar(&opts.preview, "preview", false, "show the rewrite plan without changing anything")
	f.BoolVar(&opts.allowPublished, "allow-published", false, "rewrite commits that exist upstream")
	f.BoolVar(&opts.asJSON, "json", false, "print the structured result")
	return cmd
}

type combineOptions struct {
	port           int
	message        string
	preview        bool
	allowPublished bool
	asJSON         bool
}

type syncOptions struct {
	port   int
	asJSON bool
}

func fetchCmd() *cobra.Command {
	opts := syncOptions{}
	cmd := &cobra.Command{
		Use:   "fetch",
		Short: "Fetch every remote and prune stale refs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFetch(opts)
		},
	}
	clientPortFlag(cmd, &opts.port)
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "print the finished operation")
	return cmd
}

func pullCmd() *cobra.Command {
	opts := syncOptions{}
	cmd := &cobra.Command{
		Use:   "pull",
		Short: "Fast-forward the current branch from its upstream",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPull(opts)
		},
	}
	clientPortFlag(cmd, &opts.port)
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "print the finished operation")
	return cmd
}

type pushOptions struct {
	port        int
	setUpstream bool
	remote      string
	asJSON      bool
}

func pushCmd() *cobra.Command {
	opts := pushOptions{}
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Push (or publish) the current branch",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPush(opts)
		},
	}
	clientPortFlag(cmd, &opts.port)
	cmd.Flags().BoolVar(&opts.setUpstream, "set-upstream", false, "publish the branch and set its upstream")
	cmd.Flags().StringVar(&opts.remote, "remote", "", "remote name; defaults to the branch upstream")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "print the finished operation")
	return cmd
}

func requireConfigPath() error {
	if configPathErr != nil {
		return configPathErr
	}
	return nil
}
