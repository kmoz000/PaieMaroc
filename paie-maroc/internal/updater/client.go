package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultBaseURL is the public update bucket.
const DefaultBaseURL = "https://updates.valorisystems.com/"

// Channel is the release channel directory.
const Channel = "stable"

// Client downloads from the update host. Requests are plain GETs carrying
// only a generic User-Agent: no cookies, no query, no user or company data.
type Client struct {
	Base      *url.URL
	Key       ed25519.PublicKey
	UserAgent string
	HTTP      *http.Client
}

// NewClient builds a client for baseURL (must end with "/").
func NewClient(baseURL string, key ed25519.PublicKey, version string) (*Client, error) {
	base, err := url.Parse(baseURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" {
		return nil, fmt.Errorf("adresse de mise à jour invalide: %q", baseURL)
	}
	return &Client{
		Base:      base,
		Key:       key,
		UserAgent: "RadexPaieRH/" + version,
		HTTP:      &http.Client{Timeout: 30 * time.Minute},
	}, nil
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
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, fmt.Errorf("serveur de mises à jour injoignable: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("serveur de mises à jour: %s (%s)", response.Status, rel)
	}
	return response, nil
}

// FetchManifest downloads and verifies <channel>/manifest.json.
func (c *Client) FetchManifest(ctx context.Context) (Manifest, error) {
	response, err := c.get(ctx, Channel+"/manifest.json")
	if err != nil {
		return Manifest{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxManifestBytes+1))
	if err != nil {
		return Manifest{}, err
	}
	if len(data) > maxManifestBytes {
		return Manifest{}, errors.New("manifeste trop volumineux")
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
	response, err := c.get(ctx, a.URL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.ContentLength > a.Size {
		return fmt.Errorf("%s: taille inattendue", a.URL)
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, hash), io.LimitReader(response.Body, a.Size+1))
	if err != nil {
		return fmt.Errorf("téléchargement interrompu: %w", err)
	}
	if n != a.Size {
		return fmt.Errorf("%s: %d octets reçus au lieu de %d", a.URL, n, a.Size)
	}
	if hex.EncodeToString(hash.Sum(nil)) != a.SHA256 {
		return fmt.Errorf("%s: empreinte SHA-256 incorrecte", a.URL)
	}
	return nil
}
