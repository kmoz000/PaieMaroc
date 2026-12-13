package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

// DefaultBaseURL is the public update bucket.
const DefaultBaseURL = "https://paie-updates.radex.ma/"

// Channel is the release channel directory.
const Channel = "stable"

// Timeouts of the update client. The manifest is tiny: a server that does not
// deliver it quickly is treated as unreachable. Payloads can be hundreds of MB
// on a slow line, so they have no overall deadline, only an idle limit: the
// download fails when no byte arrives for IdleTimeout.
const (
	DefaultManifestTimeout = 15 * time.Second
	DefaultIdleTimeout     = 60 * time.Second
)

// Client downloads from the update host. Requests are plain GETs carrying
// only a generic User-Agent: no cookies, no query, no user or company data.
type Client struct {
	Base      *url.URL
	Key       ed25519.PublicKey
	UserAgent string
	HTTP      *http.Client
	// ManifestTimeout bounds the whole manifest request; IdleTimeout bounds
	// the wait for response headers and between two reads of a payload.
	ManifestTimeout time.Duration
	IdleTimeout     time.Duration
}

// NewClient builds a client for baseURL (must end with "/").
func NewClient(baseURL string, key ed25519.PublicKey, version string) (*Client, error) {
	base, err := url.Parse(baseURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" {
		return nil, fmt.Errorf("adresse de mise à jour invalide: %q", baseURL)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ResponseHeaderTimeout = DefaultIdleTimeout
	return &Client{
		Base:      base,
		Key:       key,
		UserAgent: "RadexPaieRH/" + version,
		// No overall Timeout: manifest and payloads have their own limits.
		HTTP:            &http.Client{Transport: transport},
		ManifestTimeout: DefaultManifestTimeout,
		IdleTimeout:     DefaultIdleTimeout,
	}, nil
}

func (c *Client) manifestTimeout() time.Duration {
	if c.ManifestTimeout > 0 {
		return c.ManifestTimeout
	}
	return DefaultManifestTimeout
}

func (c *Client) idleTimeout() time.Duration {
	if c.IdleTimeout > 0 {
		return c.IdleTimeout
	}
	return DefaultIdleTimeout
}

// timeoutError explains a request cut by one of the client's limits.
func timeoutError(what string, limit time.Duration) error {
	return telemetry.WithCode(telemetry.CodeUpdateUnreachable, fmt.Errorf("serveur de mises à jour injoignable : aucune réponse pour %s en %s, réessayez plus tard", what, frenchDuration(limit)))
}

func frenchDuration(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	if d >= time.Second {
		return fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
	}
	return d.String()
}

// idleReader cancels the request when no byte arrives for limit.
type idleReader struct {
	body  io.Reader
	timer *time.Timer
	limit time.Duration
}

func (r *idleReader) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	if n > 0 {
		r.timer.Reset(r.limit)
	}
	return n, err
}

func (c *Client) get(ctx context.Context, rel string) (*http.Response, error) {
	if err := validRelativeURL(rel); err != nil {
		return nil, err
	}
	target := c.Base.ResolveReference(&url.URL{Path: c.Base.Path + rel})
	if target.Host != c.Base.Host || target.Scheme != c.Base.Scheme {
		return nil, errors.New("hôte de téléchargement refusé")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", c.UserAgent)
	request.Header.Set("Cache-Control", "no-cache")
	if rel == Channel+"/manifest.json" {
		request.Header.Set("Accept", "application/json")
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		// Cut by one of the client's limits: say so in French (FetchManifest / Download).
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) && !errors.Is(cause, context.DeadlineExceeded) {
			return nil, cause
		}
		return nil, telemetry.WithCode(telemetry.CodeUpdateUnreachable, fmt.Errorf("serveur de mises à jour injoignable: %w", err))
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		if blocked(response) {
			return nil, fmt.Errorf("%w (code %d)", ErrBlocked, response.StatusCode)
		}
		return nil, telemetry.WithCode(telemetry.CodeUpdateHTTPError, fmt.Errorf("serveur de mises à jour: %s (%s)", response.Status, rel))
	}
	return response, nil
}

// ErrBlocked: a protection in front of the update server (Cloudflare bot
// check, company proxy or firewall, Wi-Fi portal) answered instead of it.
var ErrBlocked = errors.New("le serveur de mises à jour a refusé la connexion automatique (protection anti-robots, proxy ou pare-feu de l'entreprise) ; réessayez plus tard ou autorisez paie-updates.radex.ma")

// ErrHTMLPage: a web page came back instead of the signed manifest.
var ErrHTMLPage = errors.New("le serveur de mises à jour a renvoyé une page web au lieu des informations de mise à jour (protection anti-robots, portail Wi-Fi ou proxy de l'entreprise) ; réessayez plus tard")

// blocked recognises a challenge or a refusal by a protection layer.
func blocked(response *http.Response) bool {
	if response.Header.Get("Cf-Mitigated") != "" {
		return true
	}
	switch response.StatusCode {
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusProxyAuthRequired:
		return strings.Contains(strings.ToLower(response.Header.Get("Server")), "cloudflare") ||
			strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/html") ||
			response.StatusCode == http.StatusProxyAuthRequired
	}
	return false
}

// looksLikeHTML: a page (challenge, portal) rather than the JSON envelope.
func looksLikeHTML(contentType string, body []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "text/html") {
		return true
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	return len(trimmed) > 0 && trimmed[0] == '<'
}

// FetchManifest downloads and verifies <channel>/manifest.json.
func (c *Client) FetchManifest(ctx context.Context) (Manifest, error) {
	limit := c.manifestTimeout()
	ctx, cancel := context.WithTimeoutCause(ctx, limit, timeoutError("le manifeste", limit))
	defer cancel()
	response, err := c.get(ctx, Channel+"/manifest.json")
	if err != nil {
		return Manifest{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxManifestBytes+1))
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return Manifest{}, cause
		}
		return Manifest{}, telemetry.WithCode(telemetry.CodeUpdateInterrupted, fmt.Errorf("lecture du manifeste interrompue: %w", err))
	}
	if len(data) > maxManifestBytes {
		return Manifest{}, telemetry.WithCode(telemetry.CodeUpdateManifest, errors.New("manifeste trop volumineux"))
	}
	if looksLikeHTML(response.Header.Get("Content-Type"), data) {
		return Manifest{}, ErrHTMLPage
	}
	manifest, err := VerifyManifest(data, c.Key)
	if err != nil {
		return Manifest{}, err
	}
	if err := manifest.CheckFresh(time.Now()); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// Download streams artifact a into w, reading at most a.Size bytes, and
// checks size and sha256. w receives unverified bytes: callers write to a
// temporary file and only use it when Download returns nil.
func (c *Client) Download(ctx context.Context, a Artifact, w io.Writer) error {
	limit := c.idleTimeout()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(limit, func() { cancel(timeoutError("le téléchargement", limit)) })
	defer timer.Stop()
	response, err := c.get(ctx, a.URL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.ContentLength > a.Size {
		return telemetry.WithCode(telemetry.CodeUpdateSize, fmt.Errorf("%s: taille inattendue", a.URL))
	}
	timer.Reset(limit)
	hash := sha256.New()
	body := &idleReader{body: response.Body, timer: timer, limit: limit}
	n, err := io.Copy(io.MultiWriter(w, hash), io.LimitReader(body, a.Size+1))
	if err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			return cause
		}
		return telemetry.WithCode(telemetry.CodeUpdateInterrupted, fmt.Errorf("téléchargement interrompu: %w", err))
	}
	if n != a.Size {
		return telemetry.WithCode(telemetry.CodeUpdateSize, fmt.Errorf("%s: %d octets reçus au lieu de %d", a.URL, n, a.Size))
	}
	if hex.EncodeToString(hash.Sum(nil)) != a.SHA256 {
		return telemetry.WithCode(telemetry.CodeUpdateChecksum, fmt.Errorf("%s: empreinte SHA-256 incorrecte", a.URL))
	}
	return nil
}
