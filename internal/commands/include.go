package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sustinbebustin/mws/internal/config"
	"github.com/sustinbebustin/mws/internal/project"
)

func newIncludeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "include <folder> [copy]",
		Short: "Clone a registered optional repo into a working copy",
		Long: `include clones a repo registered under [[optional_repos]] in .mws.toml into a
working copy (the current one by default, or a named copy). It checks out the
repo's default branch and copies any mapped env files, mirroring 'mws clone'.

Register optional repos first with 'mws add-repo --optional <url> <folder>'.

After clone and env-copy succeed, any [[optional_repos.setup]] commands for the
repo run via sh -c, then the root [[setup]] commands at the copy root. By
default a confirmation prompt summarises them; use --setup to run without
prompting or --no-setup to skip entirely; without a terminal one of them is
required when any of them is configured.

Re-running for a repo already in the copy skips the clone and the repo's
setup, renders the copy's env files again and succeeds.`,
		Example: `  mws include docs
  mws include docs feature-x --no-setup`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			folder := args[0]
			copyName := ""
			if len(args) == 2 {
				copyName = args[1]
			}
			choice, err := setupChoiceFlags(cmd)
			if err != nil {
				return err
			}
			return runInclude(cmd.Context(), reporterFor(cmd.ErrOrStderr()), folder, copyName, choice)
		},
	}
	cmd.Flags().Bool("setup", false, "run [[optional_repos.setup]] and root [[setup]] commands without prompting")
	cmd.Flags().Bool("no-setup", false, "skip [[optional_repos.setup]] and root [[setup]] commands without prompting")
	return cmd
}

func runInclude(ctx context.Context, r Reporter, folder, copyName string, choice setupChoice) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	ws, err := project.Locate(cwd)
	if err != nil {
		return err
	}
	cfg, err := config.Load(ws.MetaRoot)
	if err != nil {
		return err
	}

	repo, ok := cfg.OptionalRepo(strings.TrimSpace(folder))
	if !ok {
		return usagef("no optional repo registered with folder %q (registered: %s)\nRegister one with: mws add-repo --optional <url> %s",
			folder, listOptionalFolders(cfg), folder)
	}

	target, err := resolveCopy(ws, copyName, "mws include "+repo.Folder+" <copy>")
	if err != nil {
		return err
	}
	// The repo's setup runs only when this run clones it; the root [[setup]]
	// follows every render.
	missing := missingRepos(target, []config.Repo{repo})
	items := append(collectSetup(missing), rootSetupItems(cfg)...)
	if err := requireSetupChoice(choice, items, "mws include "+repo.Folder); err != nil {
		return err
	}
	if choice, err = settleSetupChoice(choice, items); err != nil {
		return err
	}

	if len(missing) == 0 {
		r.Info(fmt.Sprintf("%s: already present, skipping", repo.Folder))
	}
	if failed := newCloner(r, ws, target).cloneAll(ctx, r, missing); len(failed) > 0 {
		return fmt.Errorf("%s: %w", repo.Folder, failed[0].err)
	}
	wc := workingCopy{metaRoot: ws.MetaRoot, cfg: cfg, path: target}
	wc.renderEnv(r, false)

	run, err := confirmSetup(choice, items)
	if err != nil {
		return err
	}
	if run {
		exports, err := wc.exports()
		if err != nil {
			return fmt.Errorf("included %s but no setup command ran: %w", repo.Folder, err)
		}
		if failed := runSetup(ctx, r, target, exports, items, os.Stderr); len(failed) > 0 {
			return fmt.Errorf("included %s but %d setup command(s) failed:\n  %s",
				repo.Folder, len(failed), strings.Join(failed, "\n  "))
		}
	}

	r.OK(fmt.Sprintf("Included %s in %s", repo.Folder, filepath.Base(target)))
	return nil
}
