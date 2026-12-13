// Package telemetry implements the opt-in crash reports and anonymous usage
// statistics of Radex Paie & RH.
//
//   - Nothing is sent unless an administrator opted in (two separate choices:
//     crash reports, usage statistics) and no IT policy disables it.
//   - A local crash log (last MaxLocalCrashes) is always written, so the
//     user can read, copy or send one to support by hand.
//   - What is sent is queued on disk (bounded, oldest dropped) and uploaded
//     in the background with exponential back-off; nothing blocks the UI.
//   - Usage counts and timings are aggregated per day on this machine and
//     sent once the day is over: counts, ranges and p50/p95, never values.
package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Default endpoints: the custom domain first, workers.dev when the radex.ma
// zone's bot protection challenges the network.
const (
	PrimaryEndpoint  = "https://paie-telemetry.radex.ma"
	FallbackEndpoint = "https://radex-paierh-telemetry.karim-659.workers.dev"
)

const (
	DefaultMaxQueueBytes = 5 << 20
	MaxLocalCrashes      = 20
	maxTimingSamples     = 2000
)

// App identifies the build; sent with every payload.
type App struct {
	Version     string `json:"version"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Build       string `json:"build"`
	InstallType string `json:"installType"`
}

// Consent is the administrator's choice, stored in app_settings and mirrored
// in <dir>/consent.json so that failures before the database opens obey it.
type Consent struct {
	CrashReports bool   `json:"crashReports"`
	UsageStats   bool   `json:"usageStats"`
	Decided      bool   `json:"decided"`
	DecidedAt    string `json:"decidedAt,omitempty"`
}

// Sizes are the company size ranges ("1-9", "10-49", …), never exact counts.
type Sizes struct {
	Employees string `json:"employees"`
	Sites     string `json:"sites"`
	Users     string `json:"users"`
}

// Range maps a count to its bucket.
func Range(n int) string {
	switch {
	case n <= 0:
		return "0"
	case n < 10:
		return "1-9"
	case n < 50:
		return "10-49"
	case n < 200:
		return "50-199"
	case n < 1000:
		return "200-999"
	}
	return "1000+"
}

// Usage / Timing / EventsBatch / Report are the wire schema v1 of the Worker
// (telemetry/src/schema.ts).
type Usage struct {
	Feature string `json:"feature"`
	Count   int    `json:"count"`
}

type Timing struct {
	Metric string  `json:"metric"`
	P50    float64 `json:"p50"`
	P95    float64 `json:"p95"`
	N      int     `json:"n"`
}

type EventsBatch struct {
	Schema    int      `json:"schema"`
	InstallID string   `json:"installId"`
	App       App      `json:"app"`
	Day       string   `json:"day"`
	Sessions  int      `json:"sessions"`
	Sizes     *Sizes   `json:"sizes,omitempty"`
	Usage     []Usage  `json:"usage"`
	Timings   []Timing `json:"timings"`
}

type Report struct {
	Schema     int      `json:"schema"`
	InstallID  string   `json:"installId"`
	App        App      `json:"app"`
	Kind       string   `json:"kind"`
	Manual     bool     `json:"manual"`
	OccurredAt string   `json:"occurredAt"`
	Component  string   `json:"component"`
	ErrorType  string   `json:"errorType"`
	Message    string   `json:"message"`
	Stack      string   `json:"stack"`
	Frames     []string `json:"frames"`
}

// Crash kinds accepted by the Worker.
const (
	KindGoPanic     = "go_panic"
	KindGoFatal     = "go_fatal"
	KindJSError     = "js_error"
	KindReactRender = "react_render"
	KindPGStart     = "pg_start"
	KindUpdater     = "updater"
	KindError       = "error"
)

var (
	crashKinds    = map[string]bool{KindGoPanic: true, KindGoFatal: true, KindJSError: true, KindReactRender: true, KindPGStart: true, KindUpdater: true, KindError: true}
	timingMetrics = map[string]bool{"startup": true, "db_ready": true, "payroll_calc": true, "pdf_generation": true, "export": true, "cnss_export": true, "backup": true}
	reFeature     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}(:[a-z0-9_-]{1,40})?$`)
	reComponent   = regexp.MustCompile(`^[a-z][a-z0-9_.:-]{0,63}$`)
)

// ValidFeature / ValidMetric gate what the frontend may count.
func ValidFeature(name string) bool { return reFeature.MatchString(name) }
func ValidMetric(name string) bool  { return timingMetrics[name] }

// Config of a Client.
type Config struct {
	Dir           string   // <data dir>/telemetry
	App           App      //
	Endpoints     []string // empty: nothing is ever uploaded (development builds)
	HTTP          *http.Client
	Policy        func() string // non-empty: reason why an IT policy disables telemetry
	Now           func() time.Time
	Secrets       []string // user name, home folder, host name: scrubbed everywhere
	MaxQueueBytes int64
	Sizes         func() (Sizes, bool) // read at day rollover, usage stats only
	Logf          func(format string, args ...any)
}

// Client is safe for concurrent use.
type Client struct {
	cfg      Config
	scrub    Scrubber
	mu       sync.Mutex // consent, installID, metrics
	consent  Consent
	install  string
	metrics  dayMetrics
	dirty    bool
	queueMu  sync.Mutex // queue file
	wake     chan struct{}
	backoff  time.Duration
	nextSend time.Time
	// lastCrash is the stamp of the newest local crash ID.
	lastCrash int64
}

type dayMetrics struct {
	Day      string               `json:"day"`
	Sessions int                  `json:"sessions"`
	Usage    map[string]int       `json:"usage"`
	Timings  map[string][]float64 `json:"timings"`
}

func newDay(day string) dayMetrics {
	return dayMetrics{Day: day, Usage: map[string]int{}, Timings: map[string][]float64{}}
}

// New opens (or creates) the telemetry folder.
func New(cfg Config) (*Client, error) {
	if cfg.Dir == "" {
		return nil, errors.New("telemetry: dossier manquant")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Policy == nil {
		cfg.Policy = func() string { return "" }
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	if cfg.MaxQueueBytes <= 0 {
		cfg.MaxQueueBytes = DefaultMaxQueueBytes
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	if err := os.MkdirAll(filepath.Join(cfg.Dir, "crashes"), 0o700); err != nil {
		return nil, err
	}
	c := &Client{cfg: cfg, scrub: Scrubber{Secrets: cfg.Secrets}, wake: make(chan struct{}, 1)}
	_ = readJSON(c.path("consent.json"), &c.consent)
	if raw, err := os.ReadFile(c.path("install-id")); err == nil && reUUID.Match(bytes.TrimSpace(raw)) {
		c.install = string(bytes.TrimSpace(raw))
	} else if _, err := c.rotateInstallID(); err != nil {
		return nil, err
	}
	if ids := c.crashIDs(); len(ids) > 0 {
		fmt.Sscanf(ids[len(ids)-1][:19], "%d", &c.lastCrash)
	}
	c.metrics = newDay(c.today())
	if err := readJSON(c.path("metrics.json"), &c.metrics); err != nil || c.metrics.Usage == nil || c.metrics.Timings == nil {
		saved := c.metrics.Day
		c.metrics = newDay(c.today())
		if saved != "" {
			c.metrics.Day = saved
		}
	}
	return c, nil
}

var reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func (c *Client) path(name string) string { return filepath.Join(c.cfg.Dir, name) }
func (c *Client) today() string           { return c.cfg.Now().UTC().Format("2006-01-02") }

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (c *Client) rotateInstallID() (string, error) {
	id := newUUID()
	if err := writeFileAtomic(c.path("install-id"), []byte(id+"\n")); err != nil {
		return "", err
	}
	c.install = id
	return id, nil
}

// ResetInstallID draws a new random install ID (« Réinitialiser l'identifiant »).
// The queue is emptied: nothing recorded under the old ID is sent under the new one.
func (c *Client) ResetInstallID() (string, error) {
	c.mu.Lock()
	id, err := c.rotateInstallID()
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	return id, removeIfExists(c.path("queue.jsonl"))
}

// InstallID returns the current random install ID.
func (c *Client) InstallID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.install
}

// Policy returns why an IT policy disables telemetry ("" = allowed).
func (c *Client) Policy() string { return c.cfg.Policy() }

// Consent returns the stored choice (as mirrored on disk).
func (c *Client) Consent() Consent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.consent
}

// Effective is the consent actually applied (policy overrides it).
func (c *Client) Effective() Consent {
	consent := c.Consent()
	if c.cfg.Policy() != "" {
		consent.CrashReports, consent.UsageStats = false, false
	}
	return consent
}

// SetConsent stores the choice in the mirror and applies it: opting out of a
// category empties the queued payloads of that category (and, for usage
// statistics, today's local counters).
func (c *Client) SetConsent(consent Consent) error {
	c.mu.Lock()
	c.consent = consent
	if !consent.UsageStats {
		c.metrics = newDay(c.today())
		c.dirty = false
		_ = removeIfExists(c.path("metrics.json"))
	}
	c.mu.Unlock()
	if err := writeJSONAtomic(c.path("consent.json"), consent); err != nil {
		return err
	}
	c.applyPolicyToQueue()
	c.poke()
	return nil
}

// applyPolicyToQueue drops queued payloads that may no longer be sent.
func (c *Client) applyPolicyToQueue() {
	effective := c.Effective()
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	if !effective.CrashReports && !effective.UsageStats {
		_ = removeIfExists(c.path("queue.jsonl"))
		return
	}
	items := c.readQueueLocked()
	kept := items[:0]
	for _, item := range items {
		if (item.Type == "report" && effective.CrashReports) || (item.Type == "events" && effective.UsageStats) {
			kept = append(kept, item)
		}
	}
	if len(kept) != len(items) {
		_ = c.writeQueueLocked(kept)
	}
}

func (c *Client) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// ---- usage statistics ----

// SessionStarted counts one application start (denominator of the crash-free rate).
func (c *Client) SessionStarted() {
	c.withUsage(func(m *dayMetrics) { m.Sessions++ })
}

// CountFeature counts one use of a page or feature ("page:payroll").
func (c *Client) CountFeature(name string) {
	if !ValidFeature(name) {
		return
	}
	c.withUsage(func(m *dayMetrics) {
		if _, ok := m.Usage[name]; ok || len(m.Usage) < 120 {
			m.Usage[name]++
		}
	})
}

// Timing records one duration of a known metric (startup, payroll_calc…).
func (c *Client) Timing(metric string, d time.Duration) {
	if !ValidMetric(metric) || d < 0 {
		return
	}
	ms := math.Round(float64(d.Microseconds())/100) / 10
	c.withUsage(func(m *dayMetrics) {
		samples := m.Timings[metric]
		if len(samples) >= maxTimingSamples {
			samples[mrand.IntN(len(samples))] = ms // bounded: random replacement
		} else {
			samples = append(samples, ms)
		}
		m.Timings[metric] = samples
	})
}

// Since is a helper for `defer client.Since("export", time.Now())`.
func (c *Client) Since(metric string, start time.Time) {
	if c != nil {
		c.Timing(metric, time.Since(start))
	}
}

func (c *Client) withUsage(update func(*dayMetrics)) {
	if c == nil || !c.Effective().UsageStats {
		return
	}
	c.mu.Lock()
	finished := c.rolloverLocked()
	update(&c.metrics)
	c.dirty = true
	c.mu.Unlock()
	c.enqueueDay(finished)
}

// enqueueDay queues the batch of a finished day (outside c.mu: the size
// callback reads the database).
func (c *Client) enqueueDay(batch *EventsBatch) {
	if batch == nil {
		return
	}
	if c.cfg.Sizes != nil {
		if sizes, ok := c.cfg.Sizes(); ok {
			batch.Sizes = &sizes
		}
	}
	c.enqueue("events", *batch)
}

// rolloverLocked starts a new day and returns the finished day's batch (nil if empty).
func (c *Client) rolloverLocked() *EventsBatch {
	today := c.today()
	if c.metrics.Day == today {
		return nil
	}
	finished := c.metrics
	c.metrics = newDay(today)
	c.dirty = true
	if finished.Day == "" || (finished.Sessions == 0 && len(finished.Usage) == 0 && len(finished.Timings) == 0) {
		return nil
	}
	batch := EventsBatch{Schema: 1, App: c.cfg.App, Day: finished.Day, Sessions: finished.Sessions, Usage: []Usage{}, Timings: []Timing{}}
	features := make([]string, 0, len(finished.Usage))
	for name := range finished.Usage {
		features = append(features, name)
	}
	sort.Strings(features)
	for _, name := range features {
		batch.Usage = append(batch.Usage, Usage{Feature: name, Count: min(finished.Usage[name], 100_000)})
	}
	metrics := make([]string, 0, len(finished.Timings))
	for name := range finished.Timings {
		metrics = append(metrics, name)
	}
	sort.Strings(metrics)
	for _, name := range metrics {
		samples := finished.Timings[name]
		if len(samples) == 0 {
			continue
		}
		batch.Timings = append(batch.Timings, Timing{Metric: name, P50: Percentile(samples, 50), P95: Percentile(samples, 95), N: len(samples)})
	}
	return &batch
}

// Percentile is the nearest-rank percentile of samples (ms, 0.1 precision).
func Percentile(samples []float64, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	rank := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	rank = max(0, min(rank, len(sorted)-1))
	return sorted[rank]
}

// SaveMetrics persists today's counters (called periodically and on exit).
func (c *Client) SaveMetrics() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty || !c.consent.UsageStats {
		return
	}
	if err := writeJSONAtomic(c.path("metrics.json"), c.metrics); err == nil {
		c.dirty = false
	}
}

// ---- queue ----

type queueItem struct {
	Type string          `json:"type"` // events | report
	Body json.RawMessage `json:"body"`
}

func (c *Client) enqueue(kind string, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		return
	}
	effective := c.Effective()
	if (kind == "report" && !effective.CrashReports) || (kind == "events" && !effective.UsageStats) {
		return
	}
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	items := append(c.readQueueLocked(), queueItem{Type: kind, Body: raw})
	if err := c.writeQueueLocked(items); err != nil {
		c.cfg.Logf("télémétrie: file d'attente: %v", err)
	}
	c.poke()
}

func (c *Client) readQueueLocked() []queueItem {
	raw, err := os.ReadFile(c.path("queue.jsonl"))
	if err != nil {
		return nil
	}
	var items []queueItem
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var item queueItem
		if len(bytes.TrimSpace(line)) > 0 && json.Unmarshal(line, &item) == nil && (item.Type == "events" || item.Type == "report") {
			items = append(items, item)
		}
	}
	return items
}

// writeQueueLocked keeps the newest items within MaxQueueBytes.
func (c *Client) writeQueueLocked(items []queueItem) error {
	lines := make([][]byte, 0, len(items))
	total := int64(0)
	for i := len(items) - 1; i >= 0; i-- {
		line, err := json.Marshal(items[i])
		if err != nil {
			continue
		}
		if total+int64(len(line))+1 > c.cfg.MaxQueueBytes {
			break // older items are dropped
		}
		total += int64(len(line)) + 1
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return removeIfExists(c.path("queue.jsonl"))
	}
	var buf bytes.Buffer
	for i := len(lines) - 1; i >= 0; i-- {
		buf.Write(lines[i])
		buf.WriteByte('\n')
	}
	return writeFileAtomic(c.path("queue.jsonl"), buf.Bytes())
}

// QueueLen reports the number of queued payloads (tests, diagnostics).
func (c *Client) QueueLen() int {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	return len(c.readQueueLocked())
}

// ---- upload ----

// ErrNotSent: the endpoint did not accept the payload (network, challenge page…).
var ErrNotSent = errors.New("envoi impossible")

// errPermanent: the Worker refused the payload (schema); retrying is useless.
var errPermanent = errors.New("refusé par le service")

func (c *Client) post(ctx context.Context, route string, body []byte) error {
	if len(c.cfg.Endpoints) == 0 {
		return fmt.Errorf("%w: aucun service configuré", ErrNotSent)
	}
	var last error = ErrNotSent
	for _, endpoint := range c.cfg.Endpoints {
		err := c.postOnce(ctx, strings.TrimRight(endpoint, "/")+route, body)
		if err == nil || errors.Is(err, errPermanent) {
			return err
		}
		last = err
	}
	return last
}

func (c *Client) postOnce(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "RadexPaieRH/"+c.cfg.App.Version)
	res, err := c.cfg.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotSent, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	// A bot-protection challenge answers HTML (often 403/503): not our Worker.
	var reply map[string]any
	isJSON := strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") && json.Unmarshal(raw, &reply) == nil
	switch {
	case !isJSON:
		return fmt.Errorf("%w: réponse inattendue (HTTP %d)", ErrNotSent, res.StatusCode)
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusRequestEntityTooLarge || res.StatusCode == http.StatusUnsupportedMediaType:
		return fmt.Errorf("%w: %v", errPermanent, reply["error"])
	}
	return fmt.Errorf("%w: HTTP %d", ErrNotSent, res.StatusCode)
}

// Flush rolls the day over if needed and uploads the queue once. Items are
// sent oldest first; the first transient failure stops the round.
func (c *Client) Flush(ctx context.Context) error {
	c.mu.Lock()
	var finished *EventsBatch
	if c.consent.UsageStats {
		finished = c.rolloverLocked()
	}
	c.mu.Unlock()
	c.enqueueDay(finished)
	c.SaveMetrics()
	effective := c.Effective()
	if !effective.CrashReports && !effective.UsageStats {
		c.applyPolicyToQueue()
		return nil
	}
	c.queueMu.Lock()
	items := c.readQueueLocked()
	c.queueMu.Unlock()
	sent := 0
	var failure error
	for _, item := range items {
		// Re-read before each upload: an opt-out during the round stops it.
		effective = c.Effective()
		if (item.Type == "report" && !effective.CrashReports) || (item.Type == "events" && !effective.UsageStats) {
			sent++
			continue
		}
		body, err := c.withInstallID(item)
		if err == nil {
			route := "/v1/report"
			if item.Type == "events" {
				route = "/v1/events"
			}
			err = c.post(ctx, route, body)
		}
		if err != nil && !errors.Is(err, errPermanent) {
			failure = err
			break
		}
		sent++
	}
	if sent > 0 {
		c.queueMu.Lock()
		current := c.readQueueLocked()
		// Items appended meanwhile stay; the sent head is removed.
		if sent <= len(current) && sameHead(current, items[:sent]) {
			_ = c.writeQueueLocked(current[sent:])
		}
		c.queueMu.Unlock()
	}
	return failure
}

func sameHead(current, sent []queueItem) bool {
	for i := range sent {
		if current[i].Type != sent[i].Type || !bytes.Equal(current[i].Body, sent[i].Body) {
			return false
		}
	}
	return true
}

func (c *Client) withInstallID(item queueItem) ([]byte, error) {
	id := c.InstallID()
	if item.Type == "events" {
		var batch EventsBatch
		if err := json.Unmarshal(item.Body, &batch); err != nil {
			return nil, errPermanent
		}
		batch.InstallID = id
		return json.Marshal(batch)
	}
	var report Report
	if err := json.Unmarshal(item.Body, &report); err != nil {
		return nil, errPermanent
	}
	report = report.sendable()
	report.InstallID = id
	return json.Marshal(report)
}

// Run uploads in the background until ctx ends: shortly after start, every
// 15 minutes, and when woken by a new payload, with exponential back-off
// (1 min → 6 h, jittered) after failures.
func (c *Client) Run(ctx context.Context) {
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			c.SaveMetrics()
			return
		case <-timer.C:
		case <-c.wake:
			if time.Now().Before(c.nextSend) {
				continue
			}
		}
		err := c.Flush(ctx)
		wait := 15 * time.Minute
		if err != nil {
			c.backoff = min(max(c.backoff*2, time.Minute), 6*time.Hour)
			wait = c.backoff/2 + time.Duration(mrand.Int64N(int64(c.backoff/2)+1))
			c.cfg.Logf("télémétrie: %v (nouvel essai dans %s)", err, wait.Round(time.Second))
		} else {
			c.backoff = 0
		}
		c.nextSend = time.Now().Add(wait)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)
	}
}

// ---- files ----

func readJSON(path string, target any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func writeJSONAtomic(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, raw)
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
