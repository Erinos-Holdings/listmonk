package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/bounce"
	"github.com/knadh/listmonk/internal/buflog"
	"github.com/knadh/listmonk/internal/callouts"
	"github.com/knadh/listmonk/internal/captcha"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/decisions"
	"github.com/knadh/listmonk/internal/events"
	"github.com/knadh/listmonk/internal/i18n"
	"github.com/knadh/listmonk/internal/manager"
	"github.com/knadh/listmonk/internal/media"
	"github.com/knadh/listmonk/internal/messenger/email"
	"github.com/knadh/listmonk/internal/subimporter"
	"github.com/knadh/listmonk/models"
	"github.com/knadh/paginator"
	"github.com/knadh/stuffbin"
)

// App contains the "global" shared components, controllers and fields.
type App struct {
	cfg     *Config
	urlCfg  *UrlConfig
	fs      stuffbin.FileSystem
	db      *sqlx.DB
	queries *models.Queries
	core    *core.Core
	manager *manager.Manager
	// Fork (click tracking) -- see cmd/link_fallback.go.
	linkFallbacks *linkFallbacks
	messengers    []manager.Messenger
	emailMsgr     manager.Messenger
	importer      *subimporter.Importer
	// Fork (import presets) -- parsed app.import_presets; nil hides the feature.
	importPresets []subimporter.Preset
	auth          *auth.Auth
	media         media.Store
	bounce        *bounce.Manager
	captcha       *captcha.Captcha
	i18n          *i18n.I18n
	pg            *paginator.Paginator
	events        *events.Events
	log           *log.Logger
	bufLog        *buflog.BufLog

	// Fork (render canary, INSPECT-SCOPE-SPEC §2.1) -- rendered once at startup; nil (with the
	// error) serves a 503 from GET /api/campaigns/render-canary.
	renderCanary    *renderCanary
	renderCanaryErr error

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D2) -- the WebAuthn relying party, built
	// once from app.root_url; nil (with the error) makes the passkey routes answer 503.
	webAuthn    *webauthn.WebAuthn
	webAuthnErr error

	// Fork (usage decisions, integrations USAGE-DECISIONS-SPEC D2/D6) -- the embedded lifecycle
	// items (parsed once at boot), the append-only table's store, and the Slack notice poster
	// (ERINOS_SLACK_NOTICES_WEBHOOK; disabled when unset). See cmd/usage_decisions.go.
	decisionDoc    decisions.Doc
	usageDecisions usageDecisionStore
	decisionNotice *decisionNotifier

	// Fork (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D1/D2) -- the embedded
	// call-out registry (parsed once at boot) and the append-only event table's store. A nil store
	// serves every page unapplied. See cmd/docs_callouts.go.
	calloutReg   callouts.Registry
	calloutStore calloutStore

	// Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D3) -- the short-link proxy target, from
	// sms.admin_url at boot; nil turns the link routes off (503). See cmd/sms.go.
	smsAdmin *smsAdmin

	// Fork (SKU journey live count, integrations SKU-LIVE-COUNT-SPEC D5) -- the count proxy target,
	// from lists.sku_count_url at boot; nil turns POST /api/lists/sku-count off (503). See
	// cmd/lists_sku_count.go.
	skuCountProxy *skuCountProxy

	// Fork (Claude connector session class, integrations CONNECTOR-SESSION-LENGTH-SPEC D2) -- the
	// key of the connector proof, from ERINOS_CONNECTOR_SESSION_SECRET at boot; empty means every
	// login gets a browser-class session. See cmd/connector_session.go.
	connectorSessionSecret string

	about         about
	fnOptinNotify func(models.Subscriber, []int) (int, error)

	// Channel for passing reload signals.
	chReload chan os.Signal

	// Global variable that stores the state indicating that a restart is required
	// after a settings update.
	needsRestart bool

	// First time installation with no user records in the DB. Needs user setup.
	needsUserSetup bool

	// Global state that stores data on an available remote update.
	update *AppUpdate
	sync.Mutex
}

var (
	// Buffered log writer for storing N lines of log entries for the UI.
	evStream = events.New()
	bufLog   = buflog.New(5000)
	lo       = log.New(io.MultiWriter(os.Stdout, bufLog, evStream.ErrWriter()), "", log.Ldate|log.Ltime|log.Lmicroseconds|log.Lshortfile)

	ko      = koanf.New(".")
	fs      stuffbin.FileSystem
	db      *sqlx.DB
	queries *models.Queries

	// Compile-time variables.
	buildString   string
	versionString string

	// If these are set in build ldflags and static assets (*.sql, config.toml.sample. ./frontend)
	// are not embedded (in make dist), these paths are looked up. The default values before, when not
	// overridden by build flags, are relative to the CWD at runtime.
	appDir      string = "."
	frontendDir string = "frontend/dist"
)

func init() {
	// Fork -- `go test ./cmd/` builds this package into a test binary; the runtime init
	// below (flags, config.toml, the DB connection, schema/upgrade checks, prepared queries)
	// is the app's, not the tests'. Tests build the pieces they need themselves
	// (link_redirect_db_test.go). Without this guard, package main hosts no Go tests.
	if isTestBinary() {
		return
	}

	// Initialize commandline flags.
	initFlags(ko)

	// Display version.
	if ko.Bool("version") {
		fmt.Println(buildString)
		os.Exit(0)
	}

	lo.Println(buildString)

	// Generate new config.
	if ko.Bool("new-config") {
		path := ko.Strings("config")[0]
		if err := newConfigFile(path); err != nil {
			lo.Println(err)
			os.Exit(1)
		}
		lo.Printf("generated %s. Edit and run --install", path)
		os.Exit(0)
	}

	// Load config files to pick up the database settings first.
	initConfigFiles(ko.Strings("config"), ko)

	// Load environment variables and merge into the loaded config.
	// LISTMONK_foo__bar -> foo.bar (double underscore becomes dot for nested config)
	// LISTMONK_static_dir -> static-dir (top-level keys with underscore become hyphen for CLI flags)
	if err := ko.Load(env.Provider("LISTMONK_", ".", func(s string) string {
		key := strings.ToLower(strings.TrimPrefix(s, "LISTMONK_"))
		key = strings.Replace(key, "__", ".", -1)
		// Only convert underscore to hyphen for top-level keys (CLI flags like static-dir, i18n-dir)
		// Nested config keys (containing dots) keep underscores (e.g., db.ssl_mode)
		if !strings.Contains(key, ".") {
			key = strings.Replace(key, "_", "-", -1)
		}
		return key
	}), nil); err != nil {
		lo.Fatalf("error loading config from env: %v", err)
	}

	// Connect to the database.
	db = initDB()

	// Initialize the embedded filesystem with static assets.
	fs = initFS(appDir, frontendDir, ko.String("static-dir"), ko.String("i18n-dir"))

	// Installer mode? This runs before the SQL queries are loaded and prepared
	// as the installer needs to work on an empty DB.
	if ko.Bool("install") {
		// Save the version of the last listed migration.
		install(migList[len(migList)-1].version, db, fs, !ko.Bool("yes"), ko.Bool("idempotent"))
		os.Exit(0)
	}

	// Is this a nightly build?
	isNightly := strings.Contains(versionString, "nightly")

	// Check if the DB schema is installed.
	if ok, err := checkSchema(db); err != nil {
		log.Fatalf("error checking schema in DB: %v", err)
	} else if !ok {
		lo.Fatal("the database does not appear to be setup. Run --install.")
	}

	if ko.Bool("upgrade") {
		// Even on explicit upgrade runs, for nightly builds, do not record the last
		// migration version in the DB.
		lo.Printf("running upgrade...")
		upgrade(db, fs, !ko.Bool("yes"), !isNightly)
		os.Exit(0)
	}

	// For nightly builds, always auto-run pending migrations without
	// recording the last version in the DB. Migrations are idempotent, and between
	// nightly releases, they may change multiple times.
	if isNightly {
		lo.Printf("auto-running all migrations for nightly %s since last major version", versionString)
		upgrade(db, fs, false, false)
	} else {
		// Before the queries are prepared, see if there are pending upgrades.
		checkUpgrade(db)
	}

	// Read the SQL queries from the queries file.
	qMap := readQueries(queryFilePath, fs)

	// Load settings from DB.
	if q, ok := qMap["get-settings"]; ok {
		initSettings(q.Query, db, ko)
	}

	// Prepare queries.
	queries = prepareQueries(qMap, db, ko)
}

func main() {
	var (
		// Initialize static global config.
		cfg = initConstConfig(ko)

		// Initialize static URL config.
		urlCfg = initUrlConfig(ko)

		// Initialize i18n language map.
		i18n = initI18n(ko.MustString("app.lang"), fs)

		// Initialize the media store.
		media = initMediaStore(ko)

		fbOptinNotify = makeOptinNotifyHook(ko.Bool("privacy.unsubscribe_header"), urlCfg, queries, i18n)

		// Crud core.
		core = initCore(fbOptinNotify, queries, db, i18n, ko)

		// Fork (click tracking) -- brand fallback / UTM host cache, shared by the manager's
		// send-time branch and the public link redirect.
		linkFB = newLinkFallbacks(core, i18n, ko, lo)

		// Initialize all messengers, SMTP and postback.
		msgrs = append(initSMTPMessengers(), initPostbackMessengers(ko)...)

		// Campaign manager.
		mgr = initCampaignManager(msgrs, queries, urlCfg, core, media, i18n, ko, linkFB)

		// Bulk importer.
		importer = initImporter(queries, db, core, i18n, ko)

		// Fork (import presets).
		importPresets = initImportPresets(ko, core)

		// Initialize the auth manager.
		hasUsers, auth = initAuth(core, db.DB, ko)

		// Initialize the webhook/POP3 bounce processor.
		bounce *bounce.Manager

		emailMsgr *email.Emailer

		chReload = make(chan os.Signal, 1)
	)

	// Initialize the bounce manager that processes bounces from webhooks and
	// POP3 mailbox scanning.
	if ko.Bool("bounce.enabled") {
		bounce = initBounceManager(core.RecordBounce, queries.RecordBounce, lo, ko)
	}

	// Assign the default `email` messenger to the app.
	for _, m := range msgrs {
		if m.Name() == "email" {
			emailMsgr = m.(*email.Emailer)
		}
	}

	// Initialize the global admin/sub e-mail notifier.
	initNotifs(fs, i18n, emailMsgr, urlCfg, ko)

	// Initialize and cache tx templates in memory.
	initTxTemplates(mgr, core)

	// Initialize the bounce manager that processes bounces from webhooks and
	// POP3 mailbox scanning.
	if ko.Bool("bounce.enabled") {
		go bounce.Run()
	}

	// Start cronjobs.
	initCron(core, db)

	// Start the campaign manager workers. The campaign batches (fetch from DB, push out
	// messages) get processed at the specified interval.
	go mgr.Run()

	// =========================================================================
	// Initialize the App{} with all the global shared components, controllers and fields.
	app := &App{
		cfg:           cfg,
		urlCfg:        urlCfg,
		fs:            fs,
		db:            db,
		queries:       queries,
		core:          core,
		manager:       mgr,
		linkFallbacks: linkFB,
		messengers:    msgrs,
		emailMsgr:     emailMsgr,
		importer:      importer,
		auth:          auth,
		media:         media,
		bounce:        bounce,
		captcha:       initCaptcha(),
		i18n:          i18n,
		log:           lo,
		events:        evStream,
		bufLog:        bufLog,

		pg: paginator.New(paginator.Opt{
			DefaultPerPage: 20,
			MaxPerPage:     50,
			NumPageNums:    10,
			PageParam:      "page",
			PerPageParam:   "per_page",
			AllowAll:       true,
		}),

		fnOptinNotify: fbOptinNotify,
		about:         initAbout(queries, db),
		chReload:      chReload,
		importPresets: importPresets,

		// If there are no users, then the app needs to prompt for new user setup.
		needsUserSetup: !hasUsers,
	}

	// Fork (usage decisions, integrations USAGE-DECISIONS-SPEC D2/D6): the embedded lifecycle items
	// (a malformed file is a build defect -- fail the boot), the table store, and the Slack notice
	// URL, read once here.
	decisionDoc, err := decisions.Lifecycle()
	if err != nil {
		lo.Fatalf("%v", err)
	}
	app.decisionDoc = decisionDoc
	app.usageDecisions = dbDecisionStore{q: queries}
	app.decisionNotice = newDecisionNotifier(os.Getenv("ERINOS_SLACK_NOTICES_WEBHOOK"), urlCfg.RootURL, lo)

	// Fork (Claude connector session class, integrations CONNECTOR-SESSION-LENGTH-SPEC D2): read
	// once; empty (or unset) turns connector-class sessions off, never a boot failure.
	app.connectorSessionSecret = os.Getenv("ERINOS_CONNECTOR_SESSION_SECRET")

	// Fork (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D1/D2): the embedded
	// registry (a malformed file is a build defect -- fail the boot) and the event table's store.
	calloutReg, err := callouts.Load()
	if err != nil {
		lo.Fatalf("%v", err)
	}
	app.calloutReg = calloutReg
	app.calloutStore = dbCalloutStore{db: db, q: queries}

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D2): a bad root URL never fails boot.
	app.webAuthn, app.webAuthnErr = initWebAuthn(urlCfg.RootURL, cfg.SiteName)

	// Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D3): read once; empty or ill-shaped turns
	// the short-link routes off with one log line, never a boot failure.
	app.smsAdmin = initSMSAdmin(ko.String("sms.admin_url"), lo)
	// Fork (SKU journey live count, integrations SKU-LIVE-COUNT-SPEC D5): the same, for
	// lists.sku_count_url (env LISTMONK_lists__sku_count_url).
	app.skuCountProxy = initSkuCount(ko.String("lists.sku_count_url"), lo)

	// Fork (render canary, INSPECT-SCOPE-SPEC §2.1): render the packed canary through the send
	// path now that the manager exists. A failure is logged; the endpoint then answers 503.
	if app.renderCanary, app.renderCanaryErr = initRenderCanary(fs, app.canaryRender); app.renderCanaryErr != nil {
		lo.Printf("warning: %v", app.renderCanaryErr)
	}

	// Star the update checker.
	if ko.Bool("app.check_updates") {
		go app.checkUpdates(versionString, time.Hour*24)
	}

	// Start the app server.
	srv := initHTTPServer(cfg, urlCfg, i18n, fs, app)

	// =========================================================================
	// Wait for the reload signal with a callback to gracefully shut down resources.
	// The `wait` channel is passed to awaitReload to wait for the callback to finish
	// within N seconds, or do a force reload.
	signal.Notify(chReload, syscall.SIGHUP)

	closerWait := make(chan bool)
	<-awaitReload(chReload, closerWait, func() {
		// Stop the HTTP server.
		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancel()
		srv.Shutdown(ctx)

		// Close the campaign manager.
		mgr.Close()

		// Close the DB pool.
		db.Close()

		// Close the messenger pool.
		for _, m := range app.messengers {
			m.Close()
		}

		// Signal the close.
		closerWait <- true
	})
}

// isTestBinary reports whether this process is a `go test` binary: the test runner always
// passes `-test.*` flags (paniconexit0, timeout) and names the binary `<pkg>.test`.
func isTestBinary() bool {
	if strings.HasSuffix(os.Args[0], ".test") {
		return true
	}
	for _, a := range os.Args[1:] {
		if strings.HasPrefix(a, "-test.") {
			return true
		}
	}
	return false
}
