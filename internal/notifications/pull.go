package notifications

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/nimbu/cli/internal/api"
	"github.com/nimbu/cli/internal/output"
	"github.com/nimbu/cli/internal/pullfs"
)

// Pull fetches remote notifications and writes them to disk.
func Pull(ctx context.Context, client *api.Client, root string, outputDir *os.Root, only map[string]struct{}) (PullResult, error) {
	notifications, err := api.List[api.Notification](ctx, client, "/notifications")
	if err != nil {
		return PullResult{}, err
	}
	selected := 0
	for _, notification := range notifications {
		if len(only) > 0 {
			if _, ok := only[notification.Slug]; !ok {
				continue
			}
		}
		selected++
	}
	task := output.ProgressFromContext(ctx).Counter("pull notifications", int64(selected))
	var written []string
	if outputDir == nil {
		written, err = WriteNotifications(root, notifications, only)
	} else {
		dest := pullfs.Directory{Path: outputDir.Name(), Root: outputDir}
		written, err = writeNotifications(dest, filepath.FromSlash(RelativeRoot), notifications, only)
		root = RootPath(outputDir.Name())
	}
	if err != nil {
		task.Fail(err)
		return PullResult{}, err
	}
	var slugs []string
	for _, notification := range notifications {
		if len(only) > 0 {
			if _, ok := only[notification.Slug]; !ok {
				continue
			}
		}
		slugs = append(slugs, notification.Slug)
		task.SetLabel("write " + notification.Slug)
		task.Add(1)
	}
	sort.Strings(slugs)
	task.Done("done")
	return PullResult{
		Root:    root,
		Slugs:   slugs,
		Written: written,
	}, nil
}

// WriteNotifications writes remote notifications to the local disk contract.
func WriteNotifications(root string, notifications []api.Notification, only map[string]struct{}) ([]string, error) {
	return writeNotifications(pullfs.Directory{Path: root}, ".", notifications, only)
}

func writeNotifications(dest pullfs.Directory, root string, notifications []api.Notification, only map[string]struct{}) ([]string, error) {
	if err := dest.MkdirAll(root); err != nil {
		return nil, err
	}

	sort.SliceStable(notifications, func(i, j int) bool {
		return notifications[i].Slug < notifications[j].Slug
	})

	var written []string
	for _, notification := range notifications {
		if len(only) > 0 {
			if _, ok := only[notification.Slug]; !ok {
				continue
			}
		}
		if !filepath.IsLocal(notification.Slug + ".txt") {
			return nil, fmt.Errorf("unsafe notification slug %q", notification.Slug)
		}

		baseContent, err := encodeFrontMatter([]frontMatterField{
			{Key: "description", Value: notification.Description},
			{Key: "name", Value: notification.Name},
			{Key: "subject", Value: notification.Subject},
		}, notification.Text)
		if err != nil {
			return nil, err
		}
		basePath := filepath.Join(root, notification.Slug+".txt")
		if err := dest.WriteFile(basePath, baseContent); err != nil {
			return nil, err
		}
		written = append(written, filepath.Join(dest.Path, basePath))

		if notification.HTMLEnabled && notification.HTML != "" {
			htmlPath := filepath.Join(root, notification.Slug+".html")
			if err := dest.WriteFile(htmlPath, []byte(notification.HTML)); err != nil {
				return nil, err
			}
			written = append(written, filepath.Join(dest.Path, htmlPath))
		}

		wrote, err := writeTranslations(dest, root, notification)
		if err != nil {
			return nil, err
		}
		written = append(written, wrote...)
	}

	sort.Strings(written)
	return written, nil
}

func writeTranslations(dest pullfs.Directory, root string, notification api.Notification) ([]string, error) {
	if len(notification.Translations) == 0 {
		return nil, nil
	}

	locales := make([]string, 0, len(notification.Translations))
	for locale := range notification.Translations {
		locales = append(locales, locale)
	}
	sort.Strings(locales)

	var written []string
	for _, locale := range locales {
		translation := notification.Translations[locale]
		text := stringValue(translation["text"])
		html := stringValue(translation["html"])
		subject := stringValue(translation["subject"])
		if text == notification.Text && html == notification.HTML && subject == notification.Subject {
			continue
		}
		if !filepath.IsLocal(locale) {
			return nil, fmt.Errorf("unsafe notification locale %q", locale)
		}

		localeRoot := filepath.Join(root, locale)
		if err := dest.MkdirAll(localeRoot); err != nil {
			return nil, err
		}

		txt, err := encodeFrontMatter([]frontMatterField{{Key: "subject", Value: subject}}, text)
		if err != nil {
			return nil, err
		}
		txtPath := filepath.Join(localeRoot, notification.Slug+".txt")
		if err := dest.WriteFile(txtPath, txt); err != nil {
			return nil, err
		}
		written = append(written, filepath.Join(dest.Path, txtPath))

		if notification.HTMLEnabled && html != "" {
			htmlPath := filepath.Join(localeRoot, notification.Slug+".html")
			if err := dest.WriteFile(htmlPath, []byte(html)); err != nil {
				return nil, err
			}
			written = append(written, filepath.Join(dest.Path, htmlPath))
		}
	}
	return written, nil
}
