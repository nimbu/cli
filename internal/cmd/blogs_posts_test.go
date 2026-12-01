package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nimbu/cli/internal/output"
)

func TestBlogPostsListShowsAuthorName(t *testing.T) {
	const articles = `[` +
		`{"id":"p1","slug":"hello","title":"Hello","status":"published","author":{"id":"u1","name":"Ada Lovelace","email":"ada@example.com"}},` +
		`{"id":"p2","slug":"legacy","title":"Legacy","status":"draft","author":"Grace"}` +
		`]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/blogs/nieuws/articles" {
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(articles))
	}))
	defer srv.Close()

	for _, tc := range []struct {
		name string
		mode output.Mode
		want []string
	}{
		{name: "table", mode: output.Mode{}, want: []string{"AUTHOR", "Ada Lovelace", "Grace"}},
		{name: "plain", mode: output.Mode{Plain: true}, want: []string{"p1\thello\tHello\tAda Lovelace", "p2\tlegacy\tLegacy\tGrace"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, out, _ := newAdminWorkflowTestContext(t, srv.URL, tc.mode)
			if err := (&BlogPostsListCmd{Blog: "nieuws", All: true}).Run(ctx, &RootFlags{Site: "demo"}); err != nil {
				t.Fatalf("run list: %v", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("output = %q, want %q", out.String(), want)
				}
			}
		})
	}

	t.Run("json keeps the author object", func(t *testing.T) {
		ctx, out, _ := newAdminWorkflowTestContext(t, srv.URL, output.Mode{JSON: true})
		if err := (&BlogPostsListCmd{Blog: "nieuws", All: true}).Run(ctx, &RootFlags{Site: "demo"}); err != nil {
			t.Fatalf("run list: %v", err)
		}
		var got []map[string]any
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("decode %q: %v", out.String(), err)
		}
		author, _ := got[0]["author"].(map[string]any)
		if author["email"] != "ada@example.com" || got[1]["author"] != "Grace" {
			t.Fatalf("authors = %v / %v, want API shapes unchanged", got[0]["author"], got[1]["author"])
		}
	})
}

func TestBlogPostsGetShowsAuthorName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"p1","slug":"hello","title":"Hello","status":"published","author":{"id":"u1","name":"Ada Lovelace"}}`))
	}))
	defer srv.Close()

	ctx, out, _ := newAdminWorkflowTestContext(t, srv.URL, output.Mode{})
	if err := (&BlogPostsGetCmd{Blog: "nieuws", Post: "hello"}).Run(ctx, &RootFlags{Site: "demo"}); err != nil {
		t.Fatalf("run get: %v", err)
	}
	if !strings.Contains(out.String(), "Ada Lovelace") || strings.Contains(out.String(), "map[") {
		t.Fatalf("output = %q, want author name", out.String())
	}
}
