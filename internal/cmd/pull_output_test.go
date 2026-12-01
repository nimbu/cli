package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nimbu/cli/internal/apps"
	"github.com/nimbu/cli/internal/auth"
	"github.com/nimbu/cli/internal/config"
	"github.com/nimbu/cli/internal/oauth"
)

func TestPullOutputDir(t *testing.T) {
	var requests atomic.Int32
	responses := map[string]string{
		"/themes/storefront":                       `{"templates":[{"name":"page.liquid"}]}`,
		"/themes/storefront/templates/page.liquid": `{"code":"{{ content }}"}`,
		"/apps/storefront/code":                    `[{"name":"jobs/daily.js","code":"remote code"}]`,
		"/notifications":                           `[{"slug":"welcome","text":"Hello","html_enabled":true,"html":"<p>Hello</p>","translations":{"nl":{"text":"Hallo","html":"<p>Hallo</p>"}}}]`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("pull sent %s %s, want only GET", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if site := r.Header.Get("X-Nimbu-Site"); site != "staging-site" {
			t.Errorf("site header = %q, want staging-site", site)
		}
		body, ok := responses[r.URL.Path]
		if !ok {
			t.Errorf("unexpected GET %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)

	proj, projectConfig := pullOutputTestProject(t, srv.URL)
	for _, command := range []struct {
		args     []string
		file     string
		contents string
		gets     int32
	}{
		{[]string{"themes", "pull"}, "theme/views/page.liquid", "{{ content }}", 2},
		{[]string{"apps", "code", "pull", "--only", "cloud/code/jobs/daily.js"}, "cloud/code/jobs/daily.js", "remote code", 1},
		{[]string{"notifications", "pull"}, "content/notifications/nl/welcome.html", "<p>Hallo</p>", 1},
	} {
		t.Run(strings.Join(command.args[:2], " "), func(t *testing.T) {
			projectFile := filepath.Join(proj, filepath.FromSlash(command.file))
			writePullTestFile(t, projectFile, "local project copy")

			for _, tc := range []struct {
				name     string
				setup    string
				readonly bool
				hint     string
			}{
				{name: "new", readonly: true},
				{name: "existing empty", setup: "empty", readonly: true},
				{name: "existing nonempty", setup: "nonempty", readonly: true, hint: readonlyPullOutputHint},
				{name: "project root", setup: "root", readonly: true, hint: "choose an --output-dir outside the project"},
				{name: "inside project", setup: "inside", readonly: true, hint: "choose an --output-dir outside the project"},
				{name: "without output dir", setup: "default", readonly: true, hint: readonlyHint},
				{name: "overwrite", setup: "nonempty"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					dir := filepath.Join(t.TempDir(), "parent", "download")
					switch tc.setup {
					case "empty":
						if err := os.MkdirAll(dir, 0o755); err != nil {
							t.Fatal(err)
						}
					case "nonempty":
						writePullTestFile(t, filepath.Join(dir, filepath.FromSlash(command.file)), "old download")
					case "root":
						dir = proj
					case "inside":
						dir = filepath.Join(proj, "download")
					}

					args := append([]string{"--json", "--env", "staging"}, command.args...)
					if tc.readonly {
						if tc.setup == "empty" {
							t.Setenv("NIMBU_READONLY", "true")
						} else {
							args = append(args, "--readonly")
						}
					}
					if tc.setup != "default" {
						relative, err := filepath.Rel(proj, dir)
						if err != nil {
							t.Fatal(err)
						}
						args = append(args, "--output-dir", relative)
					}
					before := requests.Load()
					code, _, stderr := captureExecute(t, args)
					assertLocalFile(t, projectFile, "local project copy")
					assertLocalFile(t, filepath.Join(proj, config.ProjectFileName), projectConfig)
					if tc.hint != "" {
						assertPullReadonlyError(t, code, stderr, tc.hint)
						if requests.Load() != before {
							t.Fatal("pull reached the API before refusing the output directory")
						}
						switch tc.setup {
						case "nonempty":
							assertLocalFile(t, filepath.Join(dir, filepath.FromSlash(command.file)), "old download")
						case "inside":
							assertPullPathMissing(t, dir)
						}
						return
					}
					if code != 0 {
						t.Fatalf("exit = %d, stderr = %s", code, stderr)
					}
					if got := requests.Load() - before; got != command.gets {
						t.Errorf("GET count = %d, want %d", got, command.gets)
					}
					assertLocalFile(t, filepath.Join(dir, filepath.FromSlash(command.file)), command.contents)
					assertPullPathMissing(t, filepath.Join(dir, config.ProjectFileName))
				})
			}
		})
	}
}

// Without a nimbu.yml there is no project to protect: the cwd is only the
// fallback root, so readonly pulls may write below it (or into it when empty).
func TestPullOutputDirWithoutProjectAllowsCwd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("pull sent %s %s, want only GET", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/notifications":
			_, _ = fmt.Fprint(w, `[{"slug":"welcome","text":"Hello"}]`)
		case "/themes/storefront":
			_, _ = fmt.Fprint(w, `{"templates":[{"name":"page.liquid"}]}`)
		case "/themes/storefront/templates/page.liquid":
			_, _ = fmt.Fprint(w, `{"code":"{{ content }}"}`)
		default:
			t.Errorf("unexpected GET %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	for _, command := range []struct {
		args []string
		file string
	}{
		{[]string{"notifications", "pull"}, "content/notifications/welcome.txt"},
		{[]string{"themes", "pull", "--theme", "storefront"}, "templates/page.liquid"},
	} {
		t.Run(strings.Join(command.args[:2], " "), func(t *testing.T) {
			for _, tc := range []struct {
				name   string
				output string
				setup  func(t *testing.T, cwd string)
				hint   string
			}{
				{name: "below cwd", output: "notif-live"},
				{name: "cwd itself", output: "."},
				{name: "non-empty cwd", output: ".", setup: func(t *testing.T, cwd string) {
					writePullTestFile(t, filepath.Join(cwd, "notes.txt"), "scratch")
				}, hint: readonlyPullOutputHint},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Setenv("XDG_CONFIG_HOME", t.TempDir())
					t.Setenv("NIMBU_TOKEN", "test-token")
					t.Setenv("NIMBU_READONLY", "false")
					t.Setenv("NIMBU_PROJECT_DIR", "")
					cwd := t.TempDir()
					t.Chdir(cwd)
					if tc.setup != nil {
						tc.setup(t, cwd)
					}

					args := append([]string{"--json", "--readonly", "--apiurl", srv.URL, "--site", "scratch-site"}, command.args...)
					args = append(args, "--output-dir", tc.output)
					code, _, stderr := captureExecute(t, args)
					if tc.hint != "" {
						assertPullReadonlyError(t, code, stderr, tc.hint)
						return
					}
					if code != 0 {
						t.Fatalf("exit = %d, stderr = %s", code, stderr)
					}
					if _, err := os.Stat(filepath.Join(cwd, tc.output, filepath.FromSlash(command.file))); err != nil {
						t.Fatalf("pulled file missing: %v", err)
					}
				})
			}
		})
	}
}

func TestPullOutputDirRefusesSymlinkIntoProject(t *testing.T) {
	proj, _ := pullOutputTestProject(t, "http://127.0.0.1:1")
	inside := filepath.Join(proj, "empty")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(inside, alias); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	for _, dir := range []string{alias, filepath.Join(alias, "new", "nested")} {
		args := []string{"--json", "--readonly", "notifications", "pull", "--output-dir", dir}
		code, _, stderr := captureExecute(t, args)
		assertPullReadonlyError(t, code, stderr, "choose an --output-dir outside the project")
		assertPullPathMissing(t, filepath.Join(inside, "new"))
	}
}

func TestPullOutputDirConfinesWritesThroughSymlinks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `[{"name":"main.js","code":"remote code"}]`)
	}))
	t.Cleanup(srv.Close)

	proj, _ := pullOutputTestProject(t, srv.URL)
	projectFile := filepath.Join(proj, "cloud", "code", "main.js")
	writePullTestFile(t, projectFile, "local project copy")
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(proj, "cloud"), filepath.Join(dir, "cloud")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	code, _, stderr := captureExecute(t, []string{
		"--json", "--env", "staging", "apps", "code", "pull", "--output-dir", dir,
	})
	if code == 0 || !strings.Contains(stderr, "cloud") {
		t.Fatalf("exit = %d, want symlink escape error, stderr = %s", code, stderr)
	}
	assertLocalFile(t, projectFile, "local project copy")
}

func TestPullOutputDirReadonlyDoesNotRefreshOAuth(t *testing.T) {
	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/notifications" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer saved-token" {
			t.Errorf("authorization = %q, want saved token", got)
		}
		gets.Add(1)
		_, _ = fmt.Fprint(w, `[{"slug":"welcome","text":"Hello"}]`)
	}))
	t.Cleanup(srv.Close)

	_, _ = pullOutputTestProject(t, srv.URL)
	t.Setenv("NIMBU_TOKEN", "")
	withFakeAuthStoresByHost(t, map[string]*fakeAuthStore{
		apps.NormalizeHost(srv.URL): {credential: auth.Credential{
			Token: "saved-token", RefreshToken: "refresh-token",
			ExpiresAt: time.Now().Add(oauth.RefreshMargin / 2),
		}},
	})
	dir := t.TempDir()
	code, _, stderr := captureExecute(t, []string{
		"--json", "--readonly", "--env", "staging", "notifications", "pull", "--output-dir", dir,
	})
	if code != 0 || gets.Load() != 1 {
		t.Fatalf("exit = %d with %d GETs, stderr = %s", code, gets.Load(), stderr)
	}
}

func TestPullOutputDirRejectsRemotePathTraversal(t *testing.T) {
	responses := map[string]string{
		"/themes/storefront": `{"templates":[{"name":"../../../outside.txt"}]}`,
		"/themes/storefront/templates/../../../outside.txt": `{"code":"theme code"}`,
		"/apps/storefront/code":                             `[{"name":"../outside.txt","code":"app code"}]`,
	}
	for _, tc := range []struct {
		command       string
		notifications string
		want          string
	}{
		{command: "themes pull", want: "unsafe pull directory"},
		{command: "apps code pull", want: "unsafe app code file name"},
		{command: "notifications pull", notifications: `[{"slug":"../../../outside","text":"Hello"}]`, want: "unsafe notification slug"},
		{command: "notifications pull", notifications: `[{"slug":"welcome","text":"Hello","translations":{"../../../escape":{"text":"Hallo"}}}]`, want: "unsafe notification locale"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/notifications" {
					_, _ = fmt.Fprint(w, tc.notifications)
					return
				}
				if body, ok := responses[r.URL.Path]; ok {
					_, _ = fmt.Fprint(w, body)
					return
				}
				http.NotFound(w, r)
			}))
			t.Cleanup(srv.Close)
			_, _ = pullOutputTestProject(t, srv.URL)
			parent := t.TempDir()
			dir := filepath.Join(parent, "download")
			args := append([]string{"--json", "--readonly", "--env", "staging"}, strings.Fields(tc.command)...)
			args = append(args, "--output-dir", dir)
			code, _, stderr := captureExecute(t, args)
			if code == 0 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("exit = %d, want error %q, stderr = %s", code, tc.want, stderr)
			}
			assertPullPathMissing(t, filepath.Join(parent, "outside.txt"))
			assertPullPathMissing(t, filepath.Join(parent, "escape"))
		})
	}
}

func pullOutputTestProject(t *testing.T, apiURL string) (string, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("NIMBU_TOKEN", "test-token")
	t.Setenv("NIMBU_READONLY", "false")
	t.Setenv("NIMBU_PROJECT_DIR", "")
	proj := t.TempDir()
	t.Chdir(proj)
	projectConfig := fmt.Sprintf(`site: project-site
theme: storefront
sync:
  roots:
    templates: [theme/views]
environments:
  staging: {host: %s, site: staging-site}
apps:
  - id: storefront
    name: storefront
    dir: cloud/code
    site: staging-site
    host: %s
`, apiURL, strings.TrimPrefix(apiURL, "http://"))
	writePullTestFile(t, filepath.Join(proj, config.ProjectFileName), projectConfig)
	return proj, projectConfig
}

func writePullTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertPullReadonlyError(t *testing.T, code int, stderr, hint string) {
	t.Helper()
	if code != ExitUsage {
		t.Fatalf("exit = %d, want %d, stderr = %s", code, ExitUsage, stderr)
	}
	if got := decodeEnvelope(t, stderr).Error; got.Code != errorReadonly || got.ExitCode != ExitUsage || got.Hint != hint {
		t.Fatalf("error = %+v, want %s/%d with hint %q", got, errorReadonly, ExitUsage, hint)
	}
}

func assertPullPathMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent, stat error = %v", path, err)
	}
}
