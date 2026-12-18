package apps

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nimbu/cli/internal/config"
)

func TestIgnoreRulesFollowGitignoreSyntax(t *testing.T) {
	tests := []struct {
		name    string
		rules   string
		path    string
		isDir   bool
		ignored bool
	}{
		{"name matches at any depth", "node_modules", "lib/node_modules", true, true},
		{"name matches a file too", "notes.js", "lib/notes.js", false, true},
		{"dir-only rule skips files", "build/", "build", false, false},
		{"dir-only rule matches dirs", "build/", "lib/build", true, true},
		{"leading slash anchors", "/main.spec.js", "lib/main.spec.js", false, false},
		{"leading slash matches at root", "/main.spec.js", "main.spec.js", false, true},
		{"middle slash anchors", "lib/tmp", "src/lib/tmp", true, false},
		{"star stays within a segment", "*.spec.js", "test/a.spec.js", false, true},
		{"anchored star stays within a segment", "test/*.js", "test/sub/a.js", false, false},
		{"question mark is one character", "v?.js", "v1.js", false, true},
		{"leading double star", "**/fixtures", "test/unit/fixtures", true, true},
		{"trailing double star", "vendor/**", "vendor/a/b.js", false, true},
		{"trailing double star leaves the dir", "vendor/**", "vendor", true, false},
		{"middle double star", "a/**/b.js", "a/b.js", false, true},
		{"middle double star spans dirs", "a/**/b.js", "a/x/y/b.js", false, true},
		{"character class", "job[0-9].js", "job7.js", false, true},
		{"negated character class", "job[!0-9].js", "job7.js", false, false},
		{"comment", "# main.js", "main.js", false, false},
		{"escaped hash", `\#main.js`, "#main.js", false, true},
		{"escaped bang", `\!main.js`, "!main.js", false, true},
		{"regexp metacharacters are literal", "a+b.js", "aab.js", false, false},
		{"last rule wins", "*.js\n!main.js", "main.js", false, false},
		{"negation then re-ignore", "*.js\n!main.js\nmain.js", "main.js", false, true},
		{"trailing spaces are trimmed", "main.js  ", "main.js", false, true},
		{"crlf line endings", "test/\r\nmain.spec.js\r\n", "main.spec.js", false, true},
		{"blank file", "\n\n", "main.js", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := parseIgnoreRules(tt.rules)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got := rules.Match(tt.path, tt.isDir); got != tt.ignored {
				t.Fatalf("Match(%q, dir=%v) with %q = %v, want %v", tt.path, tt.isDir, tt.rules, got, tt.ignored)
			}
		})
	}
}

func writeAppFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		abs := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
}

func TestCollectFilesSkipsNimbuignoredFiles(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		"code/.nimbuignore":                 "# dev tooling\nnode_modules/\ntest/\n*.spec.js\n",
		"code/main.js":                      "",
		"code/articles.js":                  "",
		"code/articles.spec.js":             "",
		"code/lib/test.js":                  "",
		"code/test/helper.js":               "",
		"code/node_modules/jest/index.js":   "",
		"code/lib/node_modules/left/pad.js": "",
	})
	files, err := CollectFiles(AppConfig{AppProjectConfig: config.AppProjectConfig{Dir: "code", Glob: "**/*.js"}, ProjectRoot: root})
	if err != nil {
		t.Fatalf("collect files: %v", err)
	}
	// lib/test.js is a file, so the dir-only "test/" rule leaves it in.
	if want := []string{"code/articles.js", "code/lib/test.js", "code/main.js"}; !reflect.DeepEqual(files, want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
}

// Like git, a file under an ignored dir stays ignored even when negated.
func TestCollectFilesCannotReincludeUnderIgnoredDir(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		"code/.nimbuignore":       "vendor/\n!vendor/keep.js\nscratch/*\n!scratch/keep.js\n",
		"code/main.js":            "",
		"code/vendor/keep.js":     "",
		"code/scratch/keep.js":    "",
		"code/scratch/discard.js": "",
	})
	files, err := CollectFiles(AppConfig{AppProjectConfig: config.AppProjectConfig{Dir: "code", Glob: "**/*.js"}, ProjectRoot: root})
	if err != nil {
		t.Fatalf("collect files: %v", err)
	}
	if want := []string{"code/main.js", "code/scratch/keep.js"}; !reflect.DeepEqual(files, want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
}

// The ignore file is read from the app dir, so it also works when the app
// lives at the project root and its rules stay relative to that dir.
func TestCollectFilesReadsIgnoreFromProjectRootApp(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		".nimbuignore":          "/scripts/\n",
		"main.js":               "",
		"scripts/build.js":      "",
		"lib/scripts/helper.js": "",
	})
	files, err := CollectFiles(AppConfig{AppProjectConfig: config.AppProjectConfig{Dir: ".", Glob: "**/*.js"}, ProjectRoot: root})
	if err != nil {
		t.Fatalf("collect files: %v", err)
	}
	if want := []string{"lib/scripts/helper.js", "main.js"}; !reflect.DeepEqual(files, want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
}

// A .nimbuignore in the project root does not apply to an app in code/.
func TestCollectFilesIgnoresOnlyTheAppDirIgnoreFile(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		".nimbuignore": "*.js\n",
		"code/main.js": "",
	})
	files, err := CollectFiles(AppConfig{AppProjectConfig: config.AppProjectConfig{Dir: "code"}, ProjectRoot: root})
	if err != nil {
		t.Fatalf("collect files: %v", err)
	}
	if want := []string{"code/main.js"}; !reflect.DeepEqual(files, want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
}

func TestCollectFilesReportsUnreadableIgnoreFile(t *testing.T) {
	root := t.TempDir()
	// A directory where the file belongs cannot be read as one.
	if err := os.MkdirAll(filepath.Join(root, "code", IgnoreFileName), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	_, err := CollectFiles(AppConfig{AppProjectConfig: config.AppProjectConfig{Dir: "code"}, ProjectRoot: root})
	if err == nil {
		t.Fatal("expected an error for an unreadable .nimbuignore")
	}
}
