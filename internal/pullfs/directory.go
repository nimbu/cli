package pullfs

import (
	"fmt"
	"os"
	"path/filepath"
)

// Directory writes pull targets relative to Path. Root confines explicit output
// directory writes, including when a destination contains symlinks.
type Directory struct {
	Path string
	Root *os.Root
}

func (d Directory) MkdirAll(name string) error {
	if !filepath.IsLocal(name) {
		return fmt.Errorf("unsafe pull directory %q", name)
	}
	if d.Root != nil {
		return d.Root.MkdirAll(name, 0o755)
	}
	return os.MkdirAll(filepath.Join(d.Path, name), 0o755)
}

func (d Directory) WriteFile(name string, data []byte) error {
	if !filepath.IsLocal(name) {
		return fmt.Errorf("unsafe pull file path %q", name)
	}
	if d.Root != nil {
		return d.Root.WriteFile(name, data, 0o644)
	}
	return os.WriteFile(filepath.Join(d.Path, name), data, 0o644)
}
