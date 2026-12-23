// Package app is the composition root (08 §3.1): it builds the shared platform dependencies
// once, constructs every domain module, publishes the module services into Deps.Services so
// modules can call each other through their exported interfaces, and registers each module's
// HTTP routes and River jobs. cmd/rovo calls it; nothing else imports the modules together.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	blobfake "github.com/storetmobiles2-code/rovo/backend/internal/adapters/blob"
	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge"
	botchallengefake "github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge/fake"
	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge/turnstile"
	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/s3blob"
	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/whatsapp"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/catalog"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/dispatch"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/identity"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ledger"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/notifications"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ordering"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/payments"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/pricing"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/promotions"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ratings"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/reporting"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/support"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/users"
	platform "github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/blob"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/clock"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/config"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/events"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/idgen"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/ratelimit"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/realtime"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/testhooks"
)

// WorkerQueues are the River queues the worker process serves and their concurrency.
var WorkerQueues = map[string]int{queue.QueueDefault: 10}

// App is the wired application: shared dependencies plus the modules in registration order.
type App struct {
	Deps    *platform.Deps
	Modules []*platform.Module
	Outbox  *testhooks.Outbox

	jobs  *queue.Registry
	queue *queue.Client
	work  bool
	// background counts the goroutines Start launched (the LISTEN loop).
	background sync.WaitGroup
}

// Options select what the process runs.
type Options struct {
	// Worker makes the River client work jobs; otherwise it is insert-only (the api process).
	Worker bool
	// Metrics receives the modules' Prometheus collectors. Nil gets a private registry (tests).
	Metrics prometheus.Registerer
}

// New builds the dependency container and all fifteen modules. It opens no listeners and starts
// no goroutines; call Start for the background pieces.
func New(cfg *config.Config, logger *slog.Logger, pool *pgxpool.Pool, opts Options) (*App, error) {
	clk := clock.Real{}

	keys, err := auth.NewKeyset(cfg.JWTSigningKey)
	if err != nil {
		return nil, fmt.Errorf("app: jwt keyset: %w", err)
	}
	fields, err := auth.NewFieldKeyring(cfg.FieldKeyID(), map[string][]byte{cfg.FieldKeyID(): cfg.FieldEncryptionKey})
	if err != nil {
		return nil, fmt.Errorf("app: field keyring: %w", err)
	}

	store, err := newBlobStore(cfg, clk)
	if err != nil {
		return nil, err
	}

	bus := realtime.NewBus(pool, logger)
	if opts.Metrics == nil {
		opts.Metrics = prometheus.NewRegistry()
	}
	deps := &platform.Deps{
		Config:      cfg,
		Logger:      logger,
		Pool:        pool,
		Clock:       clk,
		IDs:         idgen.Default{},
		Realtime:    bus,
		RateLimit:   ratelimit.New(pool, clk),
		Blob:        store,
		Tokens:      auth.NewIssuer(keys, cfg.Issuer(), clk),
		Cookies:     auth.Cookies{Secure: cfg.CookieSecure},
		Fields:      fields,
		Passwords:   auth.NewPasswordHasher(auth.DefaultArgon2, 4),
		Idempotency: httpx.NewIdempotencyStore(clk),
		Metrics:     opts.Metrics,
		Services:    map[string]any{},
	}

	a := &App{Deps: deps, Outbox: &testhooks.Outbox{}, jobs: queue.NewRegistry(), work: opts.Worker}

	// The outbox keeps login codes and messages in memory for tests; production records nothing.
	outbox := a.Outbox
	if cfg.IsProd() {
		outbox = nil
	}
	var sms notifications.SMSSender = notifications.FakeSMS{Outbox: outbox}
	if cfg.SMSProvider == "none" {
		sms = notifications.NoSMS{}
	}
	var payment payments.Provider = payments.NewFakePA(cfg.FakePAWebhookSecret, "")
	if cfg.PaymentProvider == "none" {
		payment = payments.NoProvider{}
	}
	wa := newWhatsApp(cfg, outbox)
	otp := otpSender{channel: "SMS", sms: sms, wa: wa, template: cfg.WhatsApp.LoginTemplate,
		lang: cfg.WhatsApp.LoginLang, outbox: outbox, logger: logger}
	if cfg.OTPChannel == "whatsapp" {
		otp.channel = "WHATSAPP"
	}
	challenge, err := newBotChallenge(cfg)
	if err != nil {
		return nil, err
	}

	// Modules are constructed against deps before the queue client exists; they must not enqueue
	// from New. Order follows the dependency direction (identity/geo first, read models last).
	a.Modules = []*platform.Module{
		identity.New(deps, otp, challenge),
		geo.New(deps),
		users.New(deps),
		catalog.New(deps),
		pricing.New(deps),
		promotions.New(deps),
		ordering.New(deps),
		payments.New(deps, payment),
		dispatch.New(deps),
		ledger.New(deps),
		ratings.New(deps),
		notifications.New(deps, sms, notifications.FakePush{Outbox: outbox}, wa, notifications.AlertConfig{Enabled: cfg.WhatsApp.Alerts}),
		support.New(deps),
		adminaudit.New(deps),
		reporting.New(deps),
	}
	for _, m := range a.Modules {
		if _, dup := deps.Services[m.Name]; dup {
			return nil, fmt.Errorf("app: module %q registered twice", m.Name)
		}
		deps.Services[m.Name] = m.Service
	}

	// Job registration happens before the River client is built: the client snapshots the
	// worker set at construction.
	registerPlatformJobs(a.jobs, deps)
	for _, m := range a.Modules {
		if m.Jobs != nil {
			m.Jobs(a.jobs, deps)
		}
	}
	qcfg := queue.Config{}
	if opts.Worker {
		qcfg.Queues = WorkerQueues
	}
	qc, err := queue.New(pool, a.jobs, qcfg)
	if err != nil {
		return nil, fmt.Errorf("app: queue client: %w", err)
	}
	a.queue = qc
	deps.Queue = qc
	subs := events.NewRegistry()
	for _, m := range a.Modules {
		if m.Subscribe != nil {
			m.Subscribe(subs)
		}
	}
	deps.Events = events.NewPublisher(subs, qc, bus)
	return a, nil
}

// RegisterRoutes calls every module's route registrar on the public mux and returns the names
// of the modules registered, in order.
func (a *App) RegisterRoutes(mux *httpx.Mux) []string {
	names := make([]string, 0, len(a.Modules))
	for _, m := range a.Modules {
		if m.Routes != nil {
			m.Routes(mux, a.Deps)
		}
		names = append(names, m.Name)
	}
	return names
}

// PublicMiddleware is the chain for the public API listener, outermost first: request context,
// panic recovery, security headers, body limit, edge-origin check, audience-from-Host, CSRF
// (cross-origin + client header) and principal extraction. Handlers enforce authorisation with
// httpx.Require*.
func (a *App) PublicMiddleware() []httpx.Middleware {
	cfg, logger := a.Deps.Config, a.Deps.Logger
	mw := []httpx.Middleware{
		httpx.RequestContext(logger),
		httpx.Recover(logger),
		httpx.SecurityHeaders(),
		httpx.BodyLimit(1 << 20),
		httpx.OriginVerify(cfg.TrustedOriginSecret),
		httpx.Audiences(cfg.AppHosts).ResolveAudience(),
		httpx.CrossOriginProtection(),
		httpx.RequireClientHeader(),
	}
	if id, ok := a.Deps.Service(platform.ServiceIdentity).(identity.Service); ok {
		mw = append(mw, httpx.Authenticate(httpx.AuthConfig{Issuer: id, Cookies: a.Deps.Cookies, Sessions: id}))
	}
	return mw
}

// Working reports whether this process works River jobs (false for the api-only process).
func (a *App) Working() bool { return a.work }

// Start launches the background pieces: the realtime LISTEN loop when serving the API, which ends
// when ctx is cancelled, and the River client when working jobs, which only ends with Stop.
func (a *App) Start(ctx context.Context, api bool) error {
	if api {
		a.background.Go(func() { a.Deps.Realtime.Run(ctx) })
	}
	if a.work {
		if err := a.queue.Start(ctx); err != nil {
			return fmt.Errorf("app: start river: %w", err)
		}
	}
	return nil
}

// Stop drains the River client and waits for the LISTEN loop, so nothing uses the database pool
// once it returns. Cancel the context given to Start first; close the pool afterwards.
func (a *App) Stop(ctx context.Context) error {
	var err error
	if a.work {
		err = a.queue.Stop(ctx)
	}
	a.background.Wait()
	return err
}

// otpSender delivers login codes by WhatsApp (launch, doc 34 §1) or through the SMS port.
// Outside production it also records the code in the testhooks outbox so E2E tests and local
// developers can read it (QA-16); the code is never logged.
type otpSender struct {
	channel  string // WHATSAPP or SMS
	sms      notifications.SMSSender
	wa       whatsapp.Sender
	template string
	lang     string
	outbox   *testhooks.Outbox
	logger   *slog.Logger
}

func (o otpSender) Channel() string { return o.channel }

func (o otpSender) SendOTP(ctx context.Context, phoneE164, code string, aud auth.Audience) error {
	if o.outbox != nil {
		o.outbox.Add(testhooks.Message{Channel: "OTP", To: phoneE164, Code: code,
			Meta: map[string]string{"audience": string(aud), "via": o.channel}, CreatedAt: time.Now().UTC()})
	}
	if o.channel == "WHATSAPP" {
		// Authentication templates carry the code in the body and in the copy-code button.
		_, err := o.wa.Send(ctx, whatsapp.Message{To: phoneE164, Template: o.template, Lang: o.lang,
			Body: []string{code}, Button: code})
		return err
	}
	_, err := o.sms.SendSMS(ctx, phoneE164, "otp_login", map[string]string{"code": code, "audience": string(aud)})
	return err
}

// SendOTPLockNotice tells the phone's owner that OTP login is paused after repeated wrong codes
// (doc 12 §2.2). The message carries no code and no link. On WhatsApp it is the approved
// rovo_login_paused template with the time sign-in opens again.
func (o otpSender) SendOTPLockNotice(ctx context.Context, phoneE164 string, aud auth.Audience, until time.Time) error {
	if o.channel == "WHATSAPP" {
		at := until.In(indiaTime).Format("3:04 PM")
		_, err := o.wa.Send(ctx, whatsapp.Message{To: phoneE164, Template: LoginPausedTemplate, Lang: o.lang, Body: []string{at}})
		return err
	}
	_, err := o.sms.SendSMS(ctx, phoneE164, "otp_locked", map[string]string{
		"audience": string(aud), "until": until.UTC().Format(time.RFC3339)})
	return err
}

// LoginPausedTemplate is the WhatsApp template that says sign-in is paused (body: the time it
// opens again). Its text is in docs/runbooks/whatsapp-templates.md.
const LoginPausedTemplate = "rovo_login_paused"

// indiaTime is the launch cities' clock for times shown in messages.
var indiaTime = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+1800)
	}
	return loc
}()

// newWhatsApp builds the WhatsApp sender named by ROVO_WHATSAPP_PROVIDER (config validation
// already refuses fake in prod and cloud without its id and token).
func newWhatsApp(cfg *config.Config, outbox *testhooks.Outbox) whatsapp.Sender {
	if cfg.WhatsApp.Provider == "cloud" {
		return whatsapp.NewCloud(cfg.WhatsApp.APIBase, cfg.WhatsApp.APIVersion, cfg.WhatsApp.PhoneNumberID,
			cfg.WhatsApp.AccessToken)
	}
	return whatsapp.Fake{Outbox: outbox}
}

// newBotChallenge builds the OTP bot challenge adapter named by ROVO_BOTCHALLENGE (config
// validation already refuses fake in prod and turnstile without keys).
func newBotChallenge(cfg *config.Config) (botchallenge.Verifier, error) {
	switch cfg.BotChallenge {
	case "", "fake":
		return botchallengefake.Verifier{}, nil
	case "turnstile":
		return turnstile.New(cfg.TurnstileSiteKey, cfg.TurnstileSecretKey), nil
	}
	return nil, fmt.Errorf("app: unknown bot challenge %q", cfg.BotChallenge)
}

// newBlobStore returns the S3 adapter when an endpoint is configured, and the in-memory fake
// otherwise (dev and test; config refuses a missing endpoint in prod).
func newBlobStore(cfg *config.Config, clk clock.Clock) (blob.Store, error) {
	if cfg.S3.Endpoint == "" {
		return blobfake.New(cfg.S3.PublicMediaBaseURL), nil
	}
	st, err := s3blob.New(s3blob.Config{
		Endpoint: cfg.S3.Endpoint, PresignEndpoint: cfg.S3.PresignEndpoint, Region: cfg.S3.Region,
		AccessKey: cfg.S3.AccessKey, SecretKey: cfg.S3.SecretKey, Clock: clk,
		PublicBuckets: map[string]string{cfg.S3.BucketMedia: cfg.S3.PublicMediaBaseURL},
	})
	if err != nil {
		return nil, fmt.Errorf("app: blob store: %w", err)
	}
	return st, nil
}
