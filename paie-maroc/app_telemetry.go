package main

// Opt-in crash reports and anonymous usage statistics (internal/telemetry).
// The administrator's choice lives in app_settings (store.TelemetrySettingsKey)
// and applies to every user of this installation; the client mirrors it in
// <data dir>/telemetry/consent.json so that failures before the database
// opens obey it too. A local crash log is always kept for Paramètres ›
// Diagnostic; nothing leaves the machine unless opted in, or on an explicit
// « Envoyer au support » after the exact payload was shown.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
	"github.com/wailsapp/wails/v2/pkg/logger"
)

// processStart is the reference of the « startup » timing.
var processStart = time.Now()

// frontendReports caps the errors one session may report (a render loop
// must not fill the queue).
var frontendReports atomic.Int32

const maxFrontendReports = 30

// TelemetrySettings is what Paramètres › Confidentialité shows.
type TelemetrySettings struct {
	CrashReports bool   `json:"crashReports"`
	UsageStats   bool   `json:"usageStats"`
	Decided      bool   `json:"decided"`
	Policy       string `json:"policy"`
	InstallID    string `json:"installId"`
	CanEdit      bool   `json:"canEdit"`
	Available    bool   `json:"available"`
}

// TelemetryChoice is the administrator's answer.
type TelemetryChoice struct {
	CrashReports bool `json:"crashReports"`
	UsageStats   bool `json:"usageStats"`
}

// FrontendError is a scrubbed-on-arrival error from the interface.
type FrontendError struct {
	Kind      string `json:"kind"` // js_error | react_render | updater
	Component string `json:"component"`
	ErrorType string `json:"errorType"`
	Message   string `json:"message"`
	Stack     string `json:"stack"`
}

func installType() string {
	if runningAsPackage() {
		return "msix"
	}
	switch goruntime.GOOS {
	case "windows":
		return "nsis"
	case "darwin":
		return "dmg"
	case "linux":
		return "deb"
	}
	return "other"
}

func telemetryAppInfo() telemetry.App {
	arch := goruntime.GOARCH
	if arch != "amd64" && arch != "arm64" && arch != "386" {
		arch = "other"
	}
	appVersion := version
	if appVersion != updater.DevVersion && !regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}(-[0-9A-Za-z.]{1,24})?$`).MatchString(appVersion) {
		appVersion = updater.DevVersion
	}
	return telemetry.App{Version: appVersion, OS: goruntime.GOOS, Arch: arch, Build: osBuild(), InstallType: installType()}
}

// telemetryEndpoints: none in development builds unless
// RADEXPAIERH_TELEMETRY_URL points to a test Worker.
func telemetryEndpoints() []string {
	if custom := brand.Env("TELEMETRY_URL"); custom != "" {
		return []string{custom}
	}
	if version == updater.DevVersion {
		return nil
	}
	return []string{telemetry.PrimaryEndpoint, telemetry.FallbackEndpoint}
}

// machineSecrets are scrubbed from every report wherever they appear.
func machineSecrets() []string {
	var secrets []string
	if current, err := user.Current(); err == nil {
		secrets = append(secrets, current.Username, current.Name, current.HomeDir)
		if _, name, ok := strings.Cut(current.Username, `\`); ok {
			secrets = append(secrets, name) // DOMAIN\user
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		secrets = append(secrets, home, filepath.Base(home))
	}
	if host, err := os.Hostname(); err == nil {
		secrets = append(secrets, host)
	}
	out := secrets[:0]
	for _, s := range secrets {
		if s = strings.TrimSpace(s); len(s) >= 3 {
			out = append(out, s)
		}
	}
	return out
}

func (app *App) startTelemetry(ctx context.Context, appDir string) {
	client, err := telemetry.New(telemetry.Config{
		Dir:       filepath.Join(appDir, "telemetry"),
		App:       telemetryAppInfo(),
		Endpoints: telemetryEndpoints(),
		Policy:    telemetry.PolicyReason,
		Secrets:   machineSecrets(),
		Sizes:     app.telemetrySizes,
		Logf:      log.Printf,
	})
	if err != nil {
		log.Println("télémétrie:", err)
		return
	}
	telemetry.SetDefault(client)
	client.CaptureFatal()
	client.SessionStarted()
	telemetry.GoRecorded("telemetry", func() { client.Run(ctx) })
}

func stopTelemetry() {
	if client := telemetry.Default(); client != nil {
		client.SaveMetrics()
	}
}

func telemetryStartupDone() {
	telemetrySince("startup", processStart)
}

// telemetrySince records a duration and counts the action (usage statistics only).
func telemetrySince(metric string, start time.Time) {
	if client := telemetry.Default(); client != nil {
		client.Since(metric, start)
		client.CountFeature("action:" + metric)
	}
}

// telemetryDatabaseOpened records the database-ready time, or the
// PostgreSQL start failure (always in the local log), then applies the
// stored choice.
func (app *App) telemetryDatabaseOpened(start time.Time, openErr error) {
	client := telemetry.Default()
	if client == nil {
		return
	}
	if openErr != nil {
		client.RecordError(telemetry.KindPGStart, "pgserver", rootErrorType(openErr), openErr, telemetry.CodePGStartFailed)
		return
	}
	client.Timing("db_ready", time.Since(start))
	app.syncTelemetryConsent()
}

func rootErrorType(err error) string {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return fmt.Sprintf("%T", err)
		}
		err = next
	}
}

// syncTelemetryConsent copies the database choice into the client (and its
// mirror). A restored backup brings its own choice; it applies from here.
func (app *App) syncTelemetryConsent() {
	client := telemetry.Default()
	if client == nil || app.store == nil || app.ctx == nil {
		return
	}
	stored, err := app.store.GetTelemetryConsent(app.ctx)
	if err != nil {
		return
	}
	next := telemetry.Consent(stored)
	if next != client.Consent() {
		if err := client.SetConsent(next); err != nil {
			log.Println("télémétrie:", err)
		}
	}
}

func (app *App) telemetrySizes() (telemetry.Sizes, bool) {
	if app.store == nil || app.ctx == nil {
		return telemetry.Sizes{}, false
	}
	employees, sites, users, err := app.store.TelemetryCounts(app.ctx)
	if err != nil {
		return telemetry.Sizes{}, false
	}
	return telemetry.Sizes{Employees: telemetry.Range(employees), Sites: telemetry.Range(sites), Users: telemetry.Range(users)}, true
}

func (app *App) telemetrySettings(canEdit bool) TelemetrySettings {
	client := telemetry.Default()
	if client == nil {
		return TelemetrySettings{Policy: telemetry.PolicyReason()}
	}
	consent := client.Consent()
	return TelemetrySettings{
		CrashReports: consent.CrashReports,
		UsageStats:   consent.UsageStats,
		Decided:      consent.Decided,
		Policy:       client.Policy(),
		InstallID:    client.InstallID(),
		CanEdit:      canEdit,
		Available:    true,
	}
}

var errTelemetryUnavailable = errors.New("le module de diagnostic n'a pas pu démarrer (dossier de données inaccessible)")

// GetTelemetrySettings returns the opt-in choice (any signed-in user: the
// banner and the settings page read it; only administrators may change it).
func (app *App) GetTelemetrySettings() (TelemetrySettings, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return TelemetrySettings{}, err
	}
	app.syncTelemetryConsent()
	return app.telemetrySettings(user.Role == "admin"), nil
}

// SaveTelemetrySettings stores the administrator's choice for the whole
// installation; switching a category off also empties its queue.
func (app *App) SaveTelemetrySettings(choice TelemetryChoice) (TelemetrySettings, error) {
	if _, err := app.requireAdmin(); err != nil {
		return TelemetrySettings{}, err
	}
	consent := store.TelemetryConsent{
		CrashReports: choice.CrashReports,
		UsageStats:   choice.UsageStats,
		Decided:      true,
		DecidedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if err := app.store.SaveTelemetryConsent(app.ctx, consent); err != nil {
		return TelemetrySettings{}, err
	}
	if client := telemetry.Default(); client != nil {
		if err := client.SetConsent(telemetry.Consent(consent)); err != nil {
			return TelemetrySettings{}, err
		}
	}
	return app.telemetrySettings(true), nil
}

// ResetTelemetryID draws a new random install ID.
func (app *App) ResetTelemetryID() (TelemetrySettings, error) {
	if _, err := app.requireAdmin(); err != nil {
		return TelemetrySettings{}, err
	}
	client := telemetry.Default()
	if client == nil {
		return TelemetrySettings{}, errTelemetryUnavailable
	}
	if _, err := client.ResetInstallID(); err != nil {
		return TelemetrySettings{}, err
	}
	return app.telemetrySettings(true), nil
}

// ListCrashReports returns the local crash log, newest first (administrators).
func (app *App) ListCrashReports() ([]telemetry.LocalCrash, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	client := telemetry.Default()
	if client == nil {
		return []telemetry.LocalCrash{}, nil
	}
	return client.ListCrashes(), nil
}

// PreviewCrashReport returns exactly what « Envoyer au support » would send.
func (app *App) PreviewCrashReport(id string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	client := telemetry.Default()
	if client == nil {
		return "", errTelemetryUnavailable
	}
	body, err := client.ManualPayload(id)
	return string(body), err
}

// SendCrashReport sends one local report to support after the confirmation
// showing its payload; it works when crash reports are off, not when an IT
// policy disables telemetry. Returns the bytes sent.
func (app *App) SendCrashReport(id string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	client := telemetry.Default()
	if client == nil {
		return "", errTelemetryUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	body, err := client.SendManual(ctx, id)
	if errors.Is(err, telemetry.ErrNotSent) {
		return "", errors.New("le service de diagnostic est injoignable ; réessayez plus tard ou copiez le rapport dans un e-mail au support")
	}
	return string(body), err
}

// ClearCrashReports empties the local crash log.
func (app *App) ClearCrashReports() error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	if client := telemetry.Default(); client != nil {
		client.ClearCrashes()
	}
	return nil
}

// ReportFrontendError records an interface error (window.onerror, unhandled
// rejection, React error boundary, updater failure seen by the interface).
// Allowed before sign-in: errors on the login screen matter too.
func (app *App) ReportFrontendError(input FrontendError) error {
	client := telemetry.Default()
	if client == nil || frontendReports.Add(1) > maxFrontendReports {
		return nil
	}
	kind := input.Kind
	if kind != telemetry.KindJSError && kind != telemetry.KindReactRender && kind != telemetry.KindUpdater {
		kind = telemetry.KindJSError
	}
	component := strings.ToLower(strings.TrimSpace(input.Component))
	if component == "" {
		component = "frontend"
	}
	client.RecordCrash(kind, component, input.ErrorType, input.Message, input.Stack)
	return nil
}

// TrackFeature counts a page or feature use ("page:payroll"); ignored unless
// usage statistics are on, and for names outside the schema.
func (app *App) TrackFeature(name string) {
	if client := telemetry.Default(); client != nil {
		client.CountFeature(name)
	}
}

// TrackTiming records an interface-side duration (pdf_generation…).
func (app *App) TrackTiming(metric string, milliseconds float64) {
	if client := telemetry.Default(); client != nil && milliseconds >= 0 && milliseconds < 3_600_000 {
		client.Timing(metric, time.Duration(milliseconds*float64(time.Millisecond)))
	}
}

// telemetryLogger forwards to the Wails default logger and records the
// panics Wails recovers in bound methods ("process message error: … -> …"):
// only the method name and the scrubbed panic text are kept, never the
// call's arguments.
type telemetryLogger struct{ logger.Logger }

var (
	reBoundMethod   = regexp.MustCompile(`"name":"([A-Za-z0-9_.]{1,120})"`)
	reNotBoundPanic = regexp.MustCompile(`^(error parsing arguments|method '|No message to process|invalid message|json: |unexpected end of JSON)`)
)

func newTelemetryLogger() logger.Logger { return telemetryLogger{logger.NewDefaultLogger()} }

func (l telemetryLogger) Error(message string) {
	l.Logger.Error(message)
	rest, ok := strings.CutPrefix(message, "process message error: ")
	if !ok {
		return
	}
	at := strings.LastIndex(rest, " -> ")
	if at < 0 {
		return
	}
	panicText := rest[at+4:]
	if reNotBoundPanic.MatchString(panicText) {
		return
	}
	method := "unknown"
	if m := reBoundMethod.FindStringSubmatch(rest[:at]); m != nil {
		method = m[1]
	}
	if client := telemetry.Default(); client != nil {
		client.RecordCrash(telemetry.KindGoPanic, "binding", "panic", panicText, method+"(...)")
	}
}
