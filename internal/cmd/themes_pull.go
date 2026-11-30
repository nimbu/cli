package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nimbu/cli/internal/output"
	"github.com/nimbu/cli/internal/themes"
)

// ThemePullCmd downloads managed remote theme files.
type ThemePullCmd struct {
	Theme      string `help:"Override theme from nimbu.yml"`
	LiquidOnly bool   `help:"Only download liquid resources" name:"liquid-only"`
	OutputDir  string `help:"Write files under this directory instead of the project"`
}

// Run executes the pull command.
func (c *ThemePullCmd) Run(ctx context.Context, flags *RootFlags) error {
	if c.OutputDir == "" {
		if err := requireWrite(flags, "pull theme files"); err != nil {
			return err
		}
	}

	projectRoot, projectCfg, warnings, err := resolveThemeProjectConfig()
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		_, _ = fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}

	resolved, err := themes.ResolveConfig(projectRoot, projectCfg, c.Theme)
	if err != nil {
		return err
	}
	site, err := RequireSite(ctx, "")
	if err != nil {
		return err
	}
	outputDir, err := openPullOutputDir(flags, projectRoot, c.OutputDir)
	if err != nil {
		return err
	}
	if outputDir != nil {
		defer func() { _ = outputDir.Close() }()
	}
	client, err := getPullAPIClient(ctx, site)
	if err != nil {
		return err
	}

	ctx, tl := syncWithTimeline(ctx, "pull", resolved.Theme, false)
	defer func() {
		if tl != nil {
			tl.Close()
		}
	}()

	result, err := themes.RunPull(ctx, client, resolved, themes.PullOptions{
		Options:   themes.Options{LiquidOnly: c.LiquidOnly},
		OutputDir: outputDir,
	})
	if err != nil {
		return finishSyncTimelineError(tl, result.TimelineRendered, err)
	}

	if result.TimelineRendered {
		return nil
	}

	mode := output.FromContext(ctx)
	if mode.JSON {
		return output.JSON(ctx, result)
	}
	if mode.Plain {
		for _, action := range result.Written {
			if err := output.Plain(ctx, filepath.ToSlash(action.LocalPath)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, action := range result.Written {
		if _, err := output.Fprintf(ctx, "write %s\n", action.LocalPath); err != nil {
			return err
		}
	}
	if _, err := output.Fprintf(ctx, "pull complete: %d files\n", len(result.Written)); err != nil {
		return err
	}
	return nil
}
