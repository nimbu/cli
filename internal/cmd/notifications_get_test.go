package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nimbu/cli/internal/output"
)

// The API serves top-level notification fields in the site default locale
// whatever content_locale says, and fills translations[locale] with the
// default-language value when a locale has none of its own.
func TestNotificationsGetLocaleReturnsStoredTranslation(t *testing.T) {
	const base = `"subject":"Bevestiging","text":"Basis","html":"<p>Basis</p>"`
	for _, tc := range []struct {
		name         string
		locale       string
		translations string
		wantText     string
		wantFallback bool
		wantSettings bool
	}{
		{
			name:         "own translation",
			locale:       "fr",
			translations: `{"nl":{` + base + `},"fr":{"subject":"Confirmation","text":"Ancien","html":"<p>Ancien</p>"}}`,
			wantText:     "Ancien",
		},
		{
			name:         "falls back to default language",
			locale:       "fr",
			translations: `{"nl":{` + base + `},"fr":{` + base + `}}`,
			wantText:     "Basis",
			wantFallback: true,
			wantSettings: true,
		},
		{
			name:         "missing from translations",
			locale:       "fr",
			translations: `{"nl":{` + base + `}}`,
			wantText:     "Basis",
			wantFallback: true,
		},
		{
			name:         "default locale",
			locale:       "nl",
			translations: `{"nl":{` + base + `},"fr":{"subject":"Confirmation","text":"Ancien"}}`,
			wantText:     "Basis",
			wantSettings: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settingsRequests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/notifications/confirmation":
					if got := r.URL.Query().Get("content_locale"); got != tc.locale {
						t.Errorf("content_locale = %q, want %q", got, tc.locale)
					}
					_, _ = w.Write([]byte(`{"id":"n1","slug":"confirmation","name":"Confirmation","html_enabled":true,` + base + `,"translations":` + tc.translations + `}`))
				case "/sites/demo/settings":
					settingsRequests++
					_, _ = w.Write([]byte(`{"default_locale":"nl","locales":["nl","fr"]}`))
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			ctx, out, errOut := newAdminWorkflowTestContext(t, srv.URL, output.Mode{JSON: true})
			if err := (&NotificationsGetCmd{Notification: "confirmation", Locale: tc.locale}).Run(ctx, &RootFlags{Site: "demo"}); err != nil {
				t.Fatalf("run get: %v", err)
			}

			var got map[string]any
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatalf("decode %q: %v", out.String(), err)
			}
			if got["text"] != tc.wantText {
				t.Errorf("text = %v, want %q", got["text"], tc.wantText)
			}
			if got["locale"] != tc.locale || got["fallback"] != tc.wantFallback {
				t.Errorf("locale/fallback = %v/%v, want %s/%v", got["locale"], got["fallback"], tc.locale, tc.wantFallback)
			}
			if _, ok := got["translations"].(map[string]any); !ok {
				t.Errorf("translations dropped from output: %v", got)
			}
			warned := strings.Contains(errOut.String(), `warning: notification "confirmation" has no `+tc.locale+` translation`)
			if warned != tc.wantFallback {
				t.Errorf("stderr = %q, want warning: %v", errOut.String(), tc.wantFallback)
			}
			if (settingsRequests > 0) != tc.wantSettings {
				t.Errorf("settings requests = %d, want any: %v", settingsRequests, tc.wantSettings)
			}
		})
	}
}

func TestNotificationsGetWithoutLocaleKeepsRawDocument(t *testing.T) {
	const doc = `{"id":"n1","slug":"confirmation","name":"Confirmation","subject":"Bevestiging","text":"Basis","translations":{"fr":{"text":"Corps"}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(doc))
	}))
	defer srv.Close()

	ctx, out, errOut := newAdminWorkflowTestContext(t, srv.URL, output.Mode{JSON: true})
	if err := (&NotificationsGetCmd{Notification: "confirmation"}).Run(ctx, &RootFlags{Site: "demo"}); err != nil {
		t.Fatalf("run get: %v", err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	_ = json.Unmarshal([]byte(doc), &want)
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) || errOut.Len() != 0 {
		t.Fatalf("stdout = %s, stderr = %q, want raw document and no warning", gotJSON, errOut.String())
	}
}
