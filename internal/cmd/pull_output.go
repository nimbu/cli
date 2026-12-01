package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/nimbu/cli/internal/api"
	"github.com/nimbu/cli/internal/config"
)

const readonlyPullOutputHint = "output dir must be new or empty in readonly mode"

func getPullAPIClient(ctx context.Context, site string) (*api.Client, error) {
	flags := ctx.Value(rootFlagsKey{}).(*RootFlags)
	// OAuth refresh rotates the server's refresh token and persists it locally.
	client, err := getAPIClient(ctx, !flags.Readonly)
	if err != nil {
		return nil, err
	}
	return client.WithSite(site), nil
}

func openPullOutputDir(flags *RootFlags, projectRoot, path string) (*os.Root, error) {
	if path == "" {
		return nil, nil
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve --output-dir: %w", err)
	}
	readonly := flags != nil && flags.Readonly
	if readonly {
		dir, err = resolvePullOutputPath(dir)
		if err != nil {
			return nil, fmt.Errorf("resolve --output-dir: %w", err)
		}
		inside, err := pullOutputInsideProject(projectRoot, dir)
		if err != nil {
			return nil, err
		}
		if inside {
			return nil, newHintedError(fmt.Errorf("cannot pull to a directory inside the project in readonly mode"),
				errorReadonly, ExitUsage, "choose an --output-dir outside the project")
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create --output-dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open --output-dir: %w", err)
	}
	if readonly {
		err = checkEmptyPullOutput(root)
		if err != nil {
			_ = root.Close()
			return nil, err
		}
	}
	return root, nil
}

// Resolve symlinks in existing parents even when the destination is new.
func resolvePullOutputPath(path string) (string, error) {
	_, err := os.Lstat(path)
	if !os.IsNotExist(err) || filepath.Dir(path) == path {
		return filepath.EvalSymlinks(path)
	}
	parent, err := resolvePullOutputPath(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func pullOutputInsideProject(projectRoot, dir string) (bool, error) {
	// Without a nimbu.yml, projectRoot is only the cwd fallback: there is no
	// project to protect, and the new-or-empty rule still guards the output.
	if _, err := os.Stat(filepath.Join(projectRoot, config.ProjectFileName)); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("stat project file: %w", err)
	}
	project, err := os.Stat(projectRoot)
	if err != nil {
		return false, fmt.Errorf("stat project root: %w", err)
	}
	// File identity also catches case and Unicode aliases on filesystems
	// where multiple spellings can refer to the same directory.
	for {
		info, err := os.Stat(dir)
		if err == nil && os.SameFile(info, project) {
			return true, nil
		}
		if err != nil && !os.IsNotExist(err) {
			return false, fmt.Errorf("stat --output-dir: %w", err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false, nil
		}
		dir = parent
	}
}

func checkEmptyPullOutput(root *os.Root) error {
	dir, err := root.Open(".")
	if err != nil {
		return fmt.Errorf("inspect --output-dir: %w", err)
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.Readdirnames(1)
	if len(entries) != 0 {
		return newHintedError(fmt.Errorf("cannot pull to a non-empty output dir in readonly mode"),
			errorReadonly, ExitUsage, readonlyPullOutputHint)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("inspect --output-dir: %w", err)
	}
	return nil
}
