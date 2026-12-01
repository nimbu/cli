package cmd

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/nimbu/cli/internal/api"
	"github.com/nimbu/cli/internal/output"
)

// NotificationsGetCmd gets a notification by slug.
type NotificationsGetCmd struct {
	Notification string `required:"" help:"Notification slug or identifier"`
	Locale       string `help:"Show this locale's stored translation; warns (JSON: fallback=true) when it has none and default-language content is shown"`
}

// Run executes the get command.
func (c *NotificationsGetCmd) Run(ctx context.Context, flags *RootFlags) error {
	site, err := RequireSite(ctx, "")
	if err != nil {
		return err
	}

	client, err := GetAPIClientWithSite(ctx, site)
	if err != nil {
		return err
	}

	var document api.Document[api.Notification]
	path := "/notifications/" + url.PathEscape(c.Notification)
	var opts []api.RequestOption
	if c.Locale != "" {
		opts = append(opts, api.WithContentLocale(c.Locale))
	}
	if err := client.Get(ctx, path, &document, opts...); err != nil {
		return fmt.Errorf("get notification: %w", err)
	}
	notification := document.Value
	display, err := localizedDocumentMap(document, c.Locale)
	if err != nil {
		return fmt.Errorf("project notification locale: %w", err)
	}

	// The API serves top-level fields in the site default locale whatever
	// content_locale says, so with --locale the projected document is the
	// answer, flagged when that locale has no translation of its own.
	var jsonData any = document
	if c.Locale != "" {
		fallback := notificationLocaleFallback(ctx, client, site, notification, c.Locale)
		display["locale"] = c.Locale
		display["fallback"] = fallback
		jsonData = display
		if fallback {
			_, _ = fmt.Fprintf(output.WriterFromContext(ctx).Err,
				"warning: notification %q has no %s translation; showing default-language content\n", notification.Slug, c.Locale)
		}
	}

	return output.Detail(ctx, jsonData, []any{display["id"], display["slug"], display["name"], display["subject"]}, []output.Field{
		output.FAlways("ID", display["id"]),
		output.FAlways("Slug", display["slug"]),
		output.FAlways("Name", display["name"]),
		output.F("Description", display["description"]),
		output.FAlways("Subject", display["subject"]),
		output.FAlways("HTML", notification.HTMLEnabled),
	})
}

// notificationLocaleFallback reports whether locale has no stored translation,
// so the API filled translations[locale] with default-language content.
func notificationLocaleFallback(ctx context.Context, client *api.Client, site string, notification api.Notification, locale string) bool {
	if notification.Translations == nil {
		// Single-locale site: the API only accepts its one (default) locale.
		return false
	}
	var translation map[string]any
	for candidate, values := range notification.Translations {
		if strings.EqualFold(normalizeLocale(candidate), normalizeLocale(locale)) {
			translation = values
			break
		}
	}
	if translation == nil {
		return true
	}
	for field, base := range map[string]string{"subject": notification.Subject, "text": notification.Text, "html": notification.HTML} {
		if value, _ := translation[field].(string); value != base {
			return false
		}
	}
	// Same content as the default language: this is either the default
	// locale itself or a fallback. Unknown default counts as a fallback.
	var settings struct {
		DefaultLocale string `json:"default_locale"`
	}
	if err := client.Get(ctx, "/sites/"+url.PathEscape(site)+"/settings", &settings); err != nil {
		return true
	}
	return !strings.EqualFold(normalizeLocale(settings.DefaultLocale), normalizeLocale(locale))
}
