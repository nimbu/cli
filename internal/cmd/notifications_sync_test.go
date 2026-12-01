package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nimbu/cli/internal/config"
	"github.com/nimbu/cli/internal/output"
)

func TestNotificationsPullWritesLegacyFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/notifications":
			_, _ = w.Write([]byte(`[{"slug":"welcome","name":"Welcome","description":"Welcome mail","subject":"Hi","text":"Body","html_enabled":true,"html":"<p>Body</p>","translations":{"nl":{"subject":"Hoi","text":"Tekst","html":"<p>Tekst</p>"}}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, _, _ := newNotificationSyncTestContext(t, srv.URL)
	withTempCWD(t, t.TempDir(), func() {
		cmd := &NotificationsPullCmd{}
		if err := cmd.Run(ctx, &RootFlags{Site: "demo"}); err != nil {
			t.Fatalf("run pull: %v", err)
		}
		base := filepath.Join("content", "notifications", "welcome.txt")
		data, err := os.ReadFile(base)
		if err != nil {
			t.Fatalf("read %s: %v", base, err)
		}
		if !strings.Contains(string(data), "description: Welcome mail") {
			t.Fatalf("unexpected base template: %s", string(data))
		}
		if _, err := os.Stat(filepath.Join("content", "notifications", "nl", "welcome.html")); err != nil {
			t.Fatalf("expected locale html file: %v", err)
		}
	})
}

func TestNotificationsPushUpsertsExistingNotification(t *testing.T) {
	var gotMethod string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sites/demo":
			_, _ = w.Write([]byte(`{"id":"demo","locales":["nl"]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/notifications/welcome":
			_, _ = w.Write([]byte(`{"slug":"welcome"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/notifications/welcome":
			gotMethod = r.Method
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				t.Fatalf("decode put body: %v", err)
			}
			_, _ = w.Write([]byte(`{"slug":"welcome"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, _, _ := newNotificationSyncTestContext(t, srv.URL)
	withTempCWD(t, t.TempDir(), func() {
		root := filepath.Join("content", "notifications")
		if err := os.MkdirAll(filepath.Join(root, "nl"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, "welcome.txt"), []byte("---\ndescription: Welcome mail\nname: Welcome\nsubject: Hi\n---\n\nBody"), 0o644); err != nil {
			t.Fatalf("write base: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, "nl", "welcome.txt"), []byte("---\nsubject: Hoi\n---\n\nTekst"), 0o644); err != nil {
			t.Fatalf("write locale: %v", err)
		}
		cmd := &NotificationsPushCmd{}
		if err := cmd.Run(ctx, &RootFlags{Site: "demo"}); err != nil {
			t.Fatalf("run push: %v", err)
		}
		if gotMethod != http.MethodPut {
			t.Fatalf("expected PUT, got %s", gotMethod)
		}
		translations := gotBody["translations"].(map[string]any)
		nl := translations["nl"].(map[string]any)
		if nl["subject"] != "Hoi" || nl["text"] != "Tekst" {
			t.Fatalf("unexpected translation body: %#v", nl)
		}
	})
}

func newNotificationSyncTestContext(t *testing.T, apiURL string) (context.Context, *strings.Builder, *strings.Builder) {
	t.Helper()
	t.Setenv("NIMBU_TOKEN", "test-token")

	flags := &RootFlags{APIURL: apiURL, Site: "demo"}
	cfg := config.Defaults()
	cfg.DefaultSite = "demo"

	out := &strings.Builder{}
	errOut := &strings.Builder{}

	ctx := context.Background()
	ctx = context.WithValue(ctx, rootFlagsKey{}, flags)
	ctx = context.WithValue(ctx, configKey{}, &cfg)
	ctx = output.WithMode(ctx, output.Mode{})
	ctx = output.WithWriter(ctx, &output.Writer{
		Out:   out,
		Err:   errOut,
		Mode:  output.Mode{},
		NoTTY: true,
	})
	return ctx, out, errOut
}

func withTempCWD(t *testing.T, dir string, fn func()) {
	t.Helper()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	defer func() {
		if err := os.Chdir(prev); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	}()
	fn()
}

func TestNotificationsPullPlainEscapesPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("tab in a directory name is not allowed on Windows")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/notifications" {
			_, _ = w.Write([]byte(`[{"slug":"welcome","name":"Welcome","subject":"Hi","text":"Body"}]`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	ctx, out, _ := newNotificationSyncTestContext(t, srv.URL)
	ctx = output.WithMode(ctx, output.Mode{Plain: true})
	dir := filepath.Join(t.TempDir(), "odd\tproj\\new")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	withTempCWD(t, dir, func() {
		if err := (&NotificationsPullCmd{}).Run(ctx, &RootFlags{Site: "demo"}); err != nil {
			t.Fatalf("run pull: %v", err)
		}
	})

	got := out.String()
	if strings.Count(got, "\n") != 1 || strings.Count(got, "\t") != 0 {
		t.Fatalf("want one escaped single-field record, got %q", got)
	}
	if !strings.Contains(got, `odd\tproj\\new`) {
		t.Fatalf("path not TSV-escaped: %q", got)
	}
}

func TestNotificationsPushSkipsPremailerSourceDirectory(t *testing.T) {
	var puts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/notifications/confirmation":
			_, _ = w.Write([]byte(`{"slug":"confirmation"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/notifications/confirmation":
			puts++
			_, _ = w.Write([]byte(`{"slug":"confirmation"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, _, errOut := newNotificationSyncTestContext(t, srv.URL)
	withTempCWD(t, t.TempDir(), func() {
		root := filepath.Join("content", "notifications")
		writePullTestFile(t, filepath.Join(root, "confirmation.txt"), "---\ndescription: Confirm\nname: Confirmation\nsubject: Hi\n---\n\nBody")
		writePullTestFile(t, filepath.Join(root, "source", "confirmation.mjml"), "<mjml></mjml>")

		cmd := &NotificationsPushCmd{Only: []string{"confirmation"}}
		if err := cmd.Run(ctx, &RootFlags{Site: "demo"}); err != nil {
			t.Fatalf("run push: %v", err)
		}
	})
	if puts != 1 {
		t.Fatalf("PUT count = %d, want 1", puts)
	}
	if want := "warning: skipped content/notifications/source/ (not a locale directory)"; !strings.Contains(errOut.String(), want) {
		t.Fatalf("stderr = %q, want %q", errOut.String(), want)
	}
}

// confirmation sorts before the fr/ directory; translations must not depend
// on the order os.ReadDir returns entries in.
func TestNotificationsPushSendsTranslationsForEveryLocaleDirectory(t *testing.T) {
	for _, tc := range []struct {
		name     string
		echo     string
		warnings []string
	}{
		{name: "stored", echo: "sent"},
		{name: "api ignored translation", echo: `{"slug":"confirmation","translations":{"fr":{"subject":"Ancien","text":"Ancien corps"}}}`, warnings: []string{"confirmation: fr translation was not stored (subject, text differ after push)"}},
		{name: "api does not echo translations", echo: `{"slug":"confirmation"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bodies []map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/notifications/confirmation":
					_, _ = w.Write([]byte(`{"slug":"confirmation"}`))
				case r.Method == http.MethodPut && r.URL.Path == "/notifications/confirmation":
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode put body: %v", err)
					}
					bodies = append(bodies, body)
					if tc.echo == "sent" {
						_ = json.NewEncoder(w).Encode(body)
						return
					}
					_, _ = w.Write([]byte(tc.echo))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			ctx, out, errOut := newNotificationSyncTestContext(t, srv.URL)
			ctx = output.WithMode(ctx, output.Mode{JSON: true})
			withTempCWD(t, t.TempDir(), func() {
				root := filepath.Join("content", "notifications")
				writePullTestFile(t, filepath.Join(root, "confirmation.txt"), "---\ndescription: Confirm\nname: Confirmation\nsubject: Bevestiging\n---\n\nBody")
				writePullTestFile(t, filepath.Join(root, "confirmation.html"), "<p>Body</p>")
				writePullTestFile(t, filepath.Join(root, "fr", "confirmation.txt"), "---\nsubject: Confirmation FR\n---\n\nCorps")
				writePullTestFile(t, filepath.Join(root, "fr", "confirmation.html"), "<p>Corps</p>")

				if err := (&NotificationsPushCmd{Only: []string{"confirmation"}}).Run(ctx, &RootFlags{Site: "demo"}); err != nil {
					t.Fatalf("run push: %v", err)
				}
			})

			if len(bodies) != 1 {
				t.Fatalf("PUT count = %d, want 1", len(bodies))
			}
			if bodies[0]["subject"] != "Bevestiging" || bodies[0]["text"] != "Body" || bodies[0]["html"] != "<p>Body</p>" {
				t.Fatalf("default-language fields changed: %#v", bodies[0])
			}
			translations, _ := bodies[0]["translations"].(map[string]any)
			fr, _ := translations["fr"].(map[string]any)
			if fr["subject"] != "Confirmation FR" || fr["text"] != "Corps" || fr["html"] != "<p>Corps</p>" {
				t.Fatalf("fr translation in PUT body = %#v, want subject/text/html from fr/", translations)
			}

			var result struct {
				Warnings []string `json:"warnings"`
			}
			if err := json.Unmarshal([]byte(out.String()), &result); err != nil {
				t.Fatalf("decode push result %q: %v", out.String(), err)
			}
			if strings.Join(result.Warnings, "\n") != strings.Join(tc.warnings, "\n") {
				t.Fatalf("warnings = %q, want %q", result.Warnings, tc.warnings)
			}
			for _, warning := range tc.warnings {
				if !strings.Contains(errOut.String(), "warning: "+warning) {
					t.Fatalf("stderr = %q, want warning %q", errOut.String(), warning)
				}
			}
		})
	}
}
