package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/alecthomas/kong"

	"github.com/nimbu/cli/internal/api"
	"github.com/nimbu/cli/internal/apps"
	"github.com/nimbu/cli/internal/auth"
	"github.com/nimbu/cli/internal/config"
	"github.com/nimbu/cli/internal/output"
)

// Build info (injected via ldflags)
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// Context keys for dependency injection.
type (
	configKey    struct{}
	rootFlagsKey struct{}
)

// QueryFlags contains flags for filtering/sorting API list responses.
// Embedded by commands that support query parameters.
type QueryFlags struct {
	Fields  string   `help:"Comma-separated fields to return" group:"Query"`
	Locale  string   `help:"Locale filter; localized resources use it as content locale" group:"Query"`
	Include string   `help:"Include related resources" group:"Query"`
	Sort    string   `help:"Sort by field, e.g. field or field:desc" group:"Query"`
	Filters []string `help:"Filter by key=value, repeatable" group:"Query"`
}

// CountQueryFlags contains query parameters that count endpoints can honor.
type CountQueryFlags struct {
	Locale  string   `help:"Locale filter; localized resources use it as content locale" group:"Query"`
	Filters []string `help:"Filter by key=value, repeatable" group:"Query"`
}

// RootFlags contains global flags available to all commands.
type RootFlags struct {
	Environment                  string `name:"env" help:"Named project environment (overrides site and API URL)"`
	SelectedEnvironmentProtected bool   `kong:"-"`
	// Essential (ungrouped — always visible in help)
	Site    string `help:"Site ID/subdomain (else nimbu.yml, config)" env:"NIMBU_SITE"`
	JSON    bool   `help:"Output JSON to stdout" default:"${json}" env:"NIMBU_JSON"`
	Plain   bool   `help:"Output stable TSV to stdout" default:"${plain}" env:"NIMBU_PLAIN"`
	Verbose bool   `help:"Enable verbose logging"`
	Debug   bool   `help:"Enable debug logging (HTTP traces)"`

	// Output (suppressed in default help)
	Color      string `help:"Color output: auto|always|never" default:"${color}" enum:"auto,always,never" env:"NIMBU_COLOR" group:"Output"`
	NoProgress bool   `help:"Disable live progress UI" env:"NIMBU_NO_PROGRESS" group:"Output"`
	Wide       bool   `help:"Never truncate table columns to fit" env:"NIMBU_WIDE" group:"Output"`

	// Agent/CI (suppressed in default help)
	Force          bool   `help:"Skip confirmations for destructive operations" group:"Agent/CI"`
	Yes            bool   `short:"y" help:"Confirm prompts and protected environments" group:"Agent/CI"`
	NoInput        bool   `help:"Never prompt; fail instead (for CI)" env:"NIMBU_NO_INPUT" group:"Agent/CI"`
	Readonly       bool   `help:"Disable all write operations" env:"NIMBU_READONLY" group:"Agent/CI"`
	EnableCommands string `help:"Comma-separated allowlist of commands" env:"NIMBU_ENABLE_COMMANDS" group:"Agent/CI"`

	// Connection (suppressed in default help)
	APIURL  string        `help:"API base URL" default:"https://api.nimbu.io" env:"NIMBU_API_URL" group:"Connection"`
	Timeout time.Duration `help:"Request timeout" default:"30s" env:"NIMBU_TIMEOUT" group:"Connection"`
}

// CLI is the root command structure.
type CLI struct {
	RootFlags `embed:""`

	HelpAll             bool                   `help:"Show all flags including hidden" name:"help-all" hidden:""`
	Version             kong.VersionFlag       `help:"Print version and exit"`
	Auth                AuthCmd                `cmd:"" help:"Authentication and credentials" section:"start"`
	Init                InitCmd                `cmd:"" help:"Bootstrap a local theme project" section:"start"`
	Sites               SitesCmd               `cmd:"" help:"Manage sites" section:"start"`
	Schema              SchemaCmd              `cmd:"" help:"Manage declarative schemas" section:"code"`
	Release             ReleaseCmd             `cmd:"" help:"Release schema, cloud code and theme" section:"code"`
	Releases            ReleasesCmd            `cmd:"" help:"List successful releases" section:"code"`
	Channels            ChannelsCmd            `cmd:"" help:"Manage channels and entries" section:"content"`
	Pages               PagesCmd               `cmd:"" help:"Manage pages" section:"content"`
	Menus               MenusCmd               `cmd:"" help:"Manage navigation menus" section:"content"`
	Products            ProductsCmd            `cmd:"" help:"Manage products" section:"commerce"`
	ShippingRates       ShippingRatesCmd       `cmd:"" name:"shipping-rates" help:"Manage shipping rates" section:"commerce"`
	Collections         CollectionsCmd         `cmd:"" help:"Manage collections" section:"commerce"`
	Coupons             CouponsCmd             `cmd:"" help:"Manage coupons" section:"commerce"`
	Domains             DomainsCmd             `cmd:"" help:"Manage custom domains" section:"admin"`
	Orders              OrdersCmd              `cmd:"" help:"Manage orders" section:"commerce"`
	Customers           CustomersCmd           `cmd:"" help:"Manage customers" section:"commerce"`
	Mails               MailsCmd               `cmd:"" aliases:"mail" help:"Sync notification templates to local files" section:"content"`
	Announcements       AnnouncementsCmd       `cmd:"" help:"Manage platform announcements" section:"admin"`
	DomainRegistrations DomainRegistrationsCmd `cmd:"" name:"domain-registrations" help:"Manage domain registrations" section:"admin"`
	Settings            SettingsCmd            `cmd:"" help:"Manage site settings" section:"admin"`
	Events              EventsCmd              `cmd:"" help:"Track and ingest events" section:"admin"`
	Realtime            RealtimeCmd            `cmd:"" help:"Realtime grants and live queries" section:"admin"`
	Notifications       NotificationsCmd       `cmd:"" help:"Manage notifications" section:"content"`
	Roles               RolesCmd               `cmd:"" help:"Manage roles" section:"admin"`
	Redirects           RedirectsCmd           `cmd:"" help:"Manage redirects" section:"admin"`
	Functions           FunctionsCmd           `cmd:"" help:"Execute cloud functions" section:"code"`
	Jobs                JobsCmd                `cmd:"" help:"Execute cloud jobs" section:"code"`
	Apps                AppsCmd                `cmd:"" help:"Manage OAuth apps" section:"code"`
	Senders             SendersCmd             `cmd:"" help:"Manage email sender domains" section:"admin"`
	Themes              ThemesCmd              `cmd:"" help:"Manage themes" section:"code"`
	Uploads             UploadsCmd             `cmd:"" help:"Manage uploads" section:"content"`
	Blogs               BlogsCmd               `cmd:"" help:"Manage blogs" section:"content"`
	Webhooks            WebhooksCmd            `cmd:"" help:"Manage webhooks" section:"admin"`
	Translations        TranslationsCmd        `cmd:"" help:"Manage translations" section:"content"`
	Server              ServerCmd              `cmd:"" help:"Run local simulator proxy with child dev server" section:"start"`
	Env                 EnvCmd                 `cmd:"" help:"Manage project environments" section:"start"`
	Config              ConfigCmd              `cmd:"" help:"Manage configuration" section:"start"`
	API                 APICmd                 `cmd:"" help:"Raw API access" section:"advanced"`
	Commands            CommandsCmd            `cmd:"" help:"Export the machine-readable command contract" section:"advanced"`
	Completion          CompletionCmd          `cmd:"" help:"Generate shell completions" section:"advanced"`
	Complete            InternalCompleteCmd    `cmd:"" name:"__complete" hidden:""`
}

// Note: ConfigCmd and CompletionCmd are implemented in their own files (config.go, completion.go)

type exitPanic struct{ code int }

// Execute runs the CLI with the given arguments and returns an exit code.
func Execute(args []string) int {
	err := execute(args)
	if err == nil {
		return 0
	}

	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		return exitErr.Code
	}
	return 1
}

func execute(args []string) (err error) {
	// Show help when no args provided
	if len(args) == 0 {
		args = []string{"--help"}
	}

	// --help-all implies --help
	hasHelpAll := false
	hasHelp := false
	for _, arg := range args {
		if arg == "--help-all" {
			hasHelpAll = true
		}
		if arg == "--help" || arg == "-h" {
			hasHelp = true
		}
	}
	if hasHelpAll && !hasHelp {
		args = append(args, "--help")
	}

	// Before newParser: it reads NIMBU_COLOR for the --color default.
	if warning := normalizeColorEnv(); warning != "" && !hasCLIFlag(args, "__complete") {
		writeRootWarning(os.Stderr, requestedJSON(args), warning)
	}
	args = normalizeColorArgs(args)

	parser, cli, err := newParser()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return err
	}
	unsetEmptyFlagEnv(parser.Model)
	// `nimbu help <cmd>` and bare command groups print help (exit 0).
	args = rewriteHelpArgs(parser.Model, args)

	defer func() {
		if r := recover(); r != nil {
			if ep, ok := r.(exitPanic); ok {
				if ep.code == 0 {
					err = nil
					return
				}
				err = &ExitError{Code: ep.code, Err: errors.New("exited")}
				return
			}
			panic(r)
		}
	}()

	kctx, err := parser.Parse(args)
	if err != nil {
		return emitEarlyError(requestedJSON(args), cli.Color, parseUsageError(err))
	}
	isInternalComplete := kctx.Command() == "__complete" || strings.HasPrefix(kctx.Command(), "__complete ")

	// Set up logging
	logLevel := slog.LevelWarn
	if cli.Verbose {
		logLevel = slog.LevelInfo
	}
	if cli.Debug {
		logLevel = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: logLevel,
	})))

	// Root context: canceled on the first Ctrl-C/SIGTERM; a second one exits 130.
	ctx, stopInterrupts := withInterrupt(context.Background())
	defer stopInterrupts()

	// Set up output mode
	outMode, err := output.FromFlags(cli.JSON, cli.Plain)
	if err != nil {
		return emitEarlyError(cli.JSON, cli.Color, newHintedError(err, errorUsageInvalid, ExitUsage,
			"pass only one of --json and --plain; check NIMBU_JSON and NIMBU_PLAIN"))
	}
	ctx = output.WithMode(ctx, outMode)

	// Set up output writer
	writer := newRootWriter(cli.RootFlags, outMode)
	ctx = output.WithWriter(ctx, writer)
	progress := output.NewProgress(ctx)
	defer progress.Close()
	ctx = output.WithProgress(ctx, progress)

	// Load config
	cfg, cfgErr := config.Read()
	warn := func(message string) {
		if !isInternalComplete {
			writeRootWarning(writer.Err, outMode.JSON, message)
		}
	}
	if cfgErr != nil {
		warn(cfgErr.Error())
	}
	cli.RootFlags = applyRootConfigDefaultsWarn(cli.RootFlags, cfg, args, warn)
	if err := applyEnvironment(&cli.RootFlags, warn); err != nil {
		return emitCommandError(ctx, err)
	}

	// Set up auth resolver after config defaults so APIURL is finalized
	host := apps.NormalizeHost(cli.APIURL)
	ctx = context.WithValue(ctx, authResolverKey{}, newAuthCredentialResolver(host))

	// Store values in context
	ctx = context.WithValue(ctx, rootFlagsKey{}, &cli.RootFlags)
	ctx = context.WithValue(ctx, configKey{}, &cfg)

	kctx.BindTo(ctx, (*context.Context)(nil))
	kctx.Bind(&cli.RootFlags)
	// Commands resolve their site lazily with RequireSite (see resolveSite),
	// so commands that need none never read nimbu.yml or the git root.

	prefetchUpdateCheck(ctx, kctx.Command(), cli.RootFlags, version)
	if err = kctx.Run(); err != nil {
		if interrupted(ctx) {
			err = &interruptedError{err: err}
		}
		return emitCommandError(ctx, err)
	}
	maybeNotifyUpdate(ctx, kctx.Command(), cli.RootFlags, version)
	return nil
}

// newRootWriter configures output from the global flags. --no-input only
// means "never prompt": terminal and color detection stay per stream.
func newRootWriter(flags RootFlags, mode output.Mode) *output.Writer {
	writer := output.DefaultWriter()
	writer.Mode = mode
	writer.Color = flags.Color
	writer.NoSpin = flags.NoProgress
	writer.Wide = flags.Wide
	return writer
}

func newParser() (*kong.Kong, *CLI, error) {
	vars := kong.Vars{
		"color":   envOr("NIMBU_COLOR", "auto"),
		"json":    boolString(os.Getenv("NIMBU_JSON") == "1" || os.Getenv("NIMBU_JSON") == "true"),
		"plain":   boolString(os.Getenv("NIMBU_PLAIN") == "1" || os.Getenv("NIMBU_PLAIN") == "true"),
		"version": VersionString(),
	}

	cli := &CLI{}
	parser, err := kong.New(
		cli,
		kong.Name("nimbu"),
		kong.Description("CLI for the Nimbu API - AI-agent first, human-friendly second"),
		kong.UsageOnError(),
		kong.Help(helpPrinter()),
		kong.ConfigureHelp(helpOptions()),
		kong.ExplicitGroups([]kong.Group{
			{Key: "Query", Title: "Query:"},
			{Key: "Output", Title: "Output:"},
			{Key: "Agent/CI", Title: "Agent/CI:"},
			{Key: "Connection", Title: "Connection:"},
		}),
		kong.Vars(vars),
		kong.Writers(os.Stdout, os.Stderr),
		kong.Exit(func(code int) { panic(exitPanic{code: code}) }),
	)
	if err != nil {
		return nil, nil, err
	}
	return parser, cli, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func applyRootConfigDefaults(flags RootFlags, cfg config.Config, args []string) RootFlags {
	return applyRootConfigDefaultsWarn(flags, cfg, args, func(message string) {
		writeRootWarning(os.Stderr, false, message)
	})
}

func applyRootConfigDefaultsWarn(flags RootFlags, cfg config.Config, args []string, warn func(string)) RootFlags {
	if cfg.APIURL != "" && !hasCLIFlag(args, "--apiurl") && os.Getenv("NIMBU_API_URL") == "" {
		flags.APIURL = cfg.APIURL
	}

	if cfg.Timeout != "" && !hasCLIFlag(args, "--timeout") && os.Getenv("NIMBU_TIMEOUT") == "" {
		if timeout, err := time.ParseDuration(cfg.Timeout); err == nil {
			flags.Timeout = timeout
		} else {
			warn(fmt.Sprintf("invalid timeout in config: %q", cfg.Timeout))
		}
	}

	return flags
}

func hasCLIFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag || strings.HasPrefix(arg, flag+"=") {
			return true
		}
	}
	return false
}

// VersionString returns the version string.
func VersionString() string {
	return fmt.Sprintf("%s (commit: %s, built: %s)", version, commit, date)
}

// ExitError represents an error with a specific exit code.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit code %d", e.Code)
}

func (e *ExitError) Unwrap() error {
	return e.Err
}

// Exit codes
const (
	ExitSuccess    = 0
	ExitGeneral    = 1
	ExitUsage      = 2
	ExitAuth       = 3
	ExitAuthz      = 4
	ExitNotFound   = 5
	ExitValidation = 6
	ExitRateLimit  = 7
	ExitNetwork    = 8
	// ExitInterrupted follows the shell convention 128 + SIGINT.
	ExitInterrupted = 130
)

// GetAPIClient creates an API client from context.
func GetAPIClient(ctx context.Context) (*api.Client, error) {
	return getAPIClient(ctx, true)
}

func getAPIClient(ctx context.Context, refresh bool) (*api.Client, error) {
	flags := ctx.Value(rootFlagsKey{}).(*RootFlags)

	client, err := newAuthenticatedClient(ctx, flags.APIURL, refresh)
	if err != nil {
		if errors.Is(err, auth.ErrNoToken) {
			return nil, fmt.Errorf("%w: run 'nimbu auth login' first", auth.ErrNoToken)
		}
		return nil, err
	}
	client = client.WithReadonly(flags.Readonly)

	// Get resolved site
	if site, ok := ctx.Value(string("")).(string); ok && site != "" {
		client = client.WithSite(site)
	}

	return client, nil
}

// GetAPIClientWithSite creates an API client with a specific site.
func GetAPIClientWithSite(ctx context.Context, site string) (*api.Client, error) {
	client, err := GetAPIClient(ctx)
	if err != nil {
		return nil, err
	}
	if site != "" {
		client = client.WithSite(site)
	}
	return client, nil
}

// GetAPIClientWithBaseURL creates an API client with a specific base URL and site.
func GetAPIClientWithBaseURL(ctx context.Context, baseURL, site string) (*api.Client, error) {
	flags := ctx.Value(rootFlagsKey{}).(*RootFlags)

	apiURL := strings.TrimSpace(baseURL)
	if apiURL == "" {
		apiURL = flags.APIURL
	}

	client, err := newAuthenticatedClient(ctx, apiURL, true)
	if err != nil {
		if errors.Is(err, auth.ErrNoToken) {
			return nil, fmt.Errorf("%w for %s: run 'NIMBU_API_URL=%s nimbu auth login' first", auth.ErrNoToken, apiURL, apiURL)
		}
		return nil, err
	}
	client = client.WithReadonly(flags.Readonly)
	if site != "" {
		client = client.WithSite(site)
	}
	return client, nil
}

// RequireSite ensures a site is specified. A non-empty site (already
// resolved upstream) is returned as is; otherwise resolveSite applies the
// documented precedence.
func RequireSite(ctx context.Context, site string) (string, error) {
	if site = strings.TrimSpace(site); site != "" {
		return site, nil
	}

	flags, _ := ctx.Value(rootFlagsKey{}).(*RootFlags)
	cfg, _ := ctx.Value(configKey{}).(*config.Config)
	resolved := resolveSite(flags, cfg)
	if resolved.Site != "" {
		return resolved.Site, nil
	}
	return "", siteRequiredError(resolved.ProjectErr)
}

// MapAPIError maps API errors to exit codes.
func MapAPIError(err error) *ExitError {
	if err == nil {
		return nil
	}

	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.IsUnauthorized():
			return &ExitError{Code: ExitAuth, Err: err}
		case apiErr.IsForbidden():
			return &ExitError{Code: ExitAuthz, Err: err}
		case apiErr.IsNotFound():
			return &ExitError{Code: ExitNotFound, Err: err}
		case apiErr.IsValidation():
			return &ExitError{Code: ExitValidation, Err: err}
		case apiErr.IsRateLimit():
			return &ExitError{Code: ExitRateLimit, Err: err}
		}
	}

	return &ExitError{Code: ExitGeneral, Err: err}
}
