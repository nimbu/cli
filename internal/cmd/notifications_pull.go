package cmd

import (
	"context"
	"path/filepath"

	"github.com/nimbu/cli/internal/notifications"
	"github.com/nimbu/cli/internal/output"
)

// NotificationsPullCmd downloads notifications into content/notifications.
type NotificationsPullCmd struct {
	Only      []string `help:"Only these notification slugs" name:"only"`
	OutputDir string   `help:"Write files under this directory instead of the project"`
}

// Run executes notifications pull.
func (c *NotificationsPullCmd) Run(ctx context.Context, flags *RootFlags) error {
	if c.OutputDir == "" {
		if err := requireWrite(flags, "pull notification templates"); err != nil {
			return err
		}
	}
	projectRoot, _, err := resolveProjectRoot()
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

	result, err := notifications.Pull(ctx, client, notifications.RootPath(projectRoot), outputDir, setFromSlice(c.Only))
	if err != nil {
		return err
	}

	mode := output.FromContext(ctx)
	if mode.JSON {
		return output.JSON(ctx, result)
	}
	if mode.Plain {
		for _, item := range result.Written {
			if err := output.Plain(ctx, filepath.ToSlash(item)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, item := range result.Written {
		if _, err := output.Fprintf(ctx, "write %s\n", item); err != nil {
			return err
		}
	}
	if _, err := output.Fprintf(ctx, "pull complete: %d files\n", len(result.Written)); err != nil {
		return err
	}
	return nil
}
