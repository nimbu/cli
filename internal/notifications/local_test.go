package notifications

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nimbu/cli/internal/api"
)

func TestWriteNotificationsWritesLegacyDiskContract(t *testing.T) {
	root := t.TempDir()
	written, err := WriteNotifications(root, []api.Notification{{
		Slug:        "order_created",
		Name:        "Order created",
		Description: "desc",
		Subject:     "Hello",
		Text:        "Body",
		HTML:        "<p>Body</p>",
		HTMLEnabled: true,
		Translations: map[string]map[string]any{
			"nl": {"subject": "Hallo", "text": "Tekst", "html": "<p>Tekst</p>"},
			"fr": {"subject": "Hello", "text": "Body", "html": "<p>Body</p>"},
		},
	}}, nil)
	if err != nil {
		t.Fatalf("write notifications: %v", err)
	}

	if len(written) != 4 {
		t.Fatalf("written count = %d", len(written))
	}
	data, err := os.ReadFile(filepath.Join(root, "order_created.txt"))
	if err != nil {
		t.Fatalf("read base txt: %v", err)
	}
	text := string(data)
	for _, needle := range []string{"description: desc", "name: Order created", "subject: Hello", "Body"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("missing %q in %q", needle, text)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "fr", "order_created.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected fr translation omitted, err=%v", err)
	}
}

func TestBuildNotificationsReadsDiskContract(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "order_created.txt"), []byte("---\nname: Order created\ndescription: desc\nsubject: Hello\n---\n\nBody"), 0o644); err != nil {
		t.Fatalf("write base txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "order_created.html"), []byte("<p>Body</p>"), 0o644); err != nil {
		t.Fatalf("write base html: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "nl"), 0o755); err != nil {
		t.Fatalf("mkdir locale: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "nl", "order_created.txt"), []byte("---\nsubject: Hallo\n---\n\nTekst"), 0o644); err != nil {
		t.Fatalf("write locale txt: %v", err)
	}

	notifications, _, err := BuildNotifications(root, nil, AllowedLocales([]string{"nl"}))
	if err != nil {
		t.Fatalf("build notifications: %v", err)
	}
	if len(notifications) != 1 {
		t.Fatalf("notification count = %d", len(notifications))
	}
	got := notifications[0]
	if !got.HTMLEnabled || got.HTML != "<p>Body</p>" {
		t.Fatalf("html mismatch: %#v", got)
	}
	if got.Text != "Body" {
		t.Fatalf("expected exact body, got %q", got.Text)
	}
	if got.Translations["nl"]["subject"] != "Hallo" {
		t.Fatalf("translation mismatch: %#v", got.Translations)
	}
}

func TestReadTemplatesRejectsMissingRequiredFields(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "broken.txt"), []byte("---\nname: Broken\n---\n\nBody"), 0o644); err != nil {
		t.Fatalf("write txt: %v", err)
	}
	_, _, err := ReadTemplates(root, nil, AllowedLocales(nil))
	if err == nil || !strings.Contains(err.Error(), "description is missing") {
		t.Fatalf("expected description error, got %v", err)
	}
}

func TestReadTemplatesRejectsUnsupportedLocaleDirectory(t *testing.T) {
	for _, dir := range []string{"xx", "pt-BR", "zz_ZZ"} {
		t.Run(dir, func(t *testing.T) {
			root := t.TempDir()
			writeLocalTestFile(t, filepath.Join(root, "order_created.txt"), "---\nname: Order created\ndescription: desc\nsubject: Hello\n---\n\nBody")
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				t.Fatalf("mkdir locale: %v", err)
			}

			_, _, err := ReadTemplates(root, nil, AllowedLocales([]string{"nl"}))
			if err == nil || !strings.Contains(err.Error(), `unsupported locale directory "`+dir+`"`) {
				t.Fatalf("expected unsupported locale error, got %v", err)
			}
		})
	}
}

func TestReadTemplatesSkipsNonLocaleDirectories(t *testing.T) {
	root := t.TempDir()
	writeLocalTestFile(t, filepath.Join(root, "confirmation.txt"), "---\nname: Confirmation\ndescription: desc\nsubject: Hello\n---\n\nBody")
	writeLocalTestFile(t, filepath.Join(root, "fr", "confirmation.txt"), "---\nsubject: Bonjour\n---\n\nCorps")
	writeLocalTestFile(t, filepath.Join(root, "source", "confirmation.mjml"), "<mjml></mjml>")
	writeLocalTestFile(t, filepath.Join(root, "premailer", "layout.html"), "<html></html>")

	templates, skipped, err := ReadTemplates(root, nil, AllowedLocales(nil))
	if err != nil {
		t.Fatalf("read templates: %v", err)
	}
	if len(templates) != 1 || templates[0].Slug != "confirmation" {
		t.Fatalf("templates = %#v", templates)
	}
	if strings.Join(skipped, ",") != "premailer,source" {
		t.Fatalf("skipped = %v, want [premailer source]", skipped)
	}
}

func writeLocalTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadTemplatesReadsTranslationsForSlugsSortedBeforeLocaleDirectory(t *testing.T) {
	root := t.TempDir()
	writeLocalTestFile(t, filepath.Join(root, "confirmation.txt"), "---\nname: Confirmation\ndescription: desc\nsubject: Hello\n---\n\nBody")
	writeLocalTestFile(t, filepath.Join(root, "fr", "confirmation.txt"), "---\nsubject: Bonjour\n---\n\nCorps")
	writeLocalTestFile(t, filepath.Join(root, "fr", "confirmation.html"), "<p>Corps</p>")

	templates, _, err := ReadTemplates(root, nil, AllowedLocales([]string{"nl", "fr"}))
	if err != nil {
		t.Fatalf("read templates: %v", err)
	}
	if len(templates) != 1 {
		t.Fatalf("templates = %#v", templates)
	}
	want := Translation{Subject: "Bonjour", Text: "Corps", HTML: "<p>Corps</p>"}
	if got := templates[0].Translations["fr"]; got != want {
		t.Fatalf("fr translation = %#v, want %#v", got, want)
	}
}
