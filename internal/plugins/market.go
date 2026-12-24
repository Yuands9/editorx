package plugins

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const MaxCatalogBytes = 2 << 20

var ErrCatalogNotPublished = errors.New("plugin catalog has not been published")
var ErrCatalogInvalid = errors.New("plugin catalog failed verification")

type Release struct {
	Manifest Manifest `json:"manifest"`
	URL      string   `json:"url"`
	SHA256   string   `json:"sha256"`
	Bytes    int64    `json:"bytes"`
	Notes    string   `json:"notes,omitempty"`
}

type Catalog struct {
	Schema   int       `json:"schema"`
	Releases []Release `json:"releases"`
}

type signedCatalog struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}

func VerifyCatalog(raw []byte, key ed25519.PublicKey) (Catalog, error) {
	var envelope signedCatalog
	if len(raw) > MaxCatalogBytes {
		return Catalog{}, errors.New("plugin catalog exceeds size limit")
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return Catalog{}, err
	}
	body, err := base64.StdEncoding.DecodeString(envelope.Payload)
	if err != nil {
		return Catalog{}, err
	}
	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, body, signature) {
		return Catalog{}, errors.New("plugin catalog signature cannot be verified")
	}
	var catalog Catalog
	if err = json.Unmarshal(body, &catalog); err != nil {
		return Catalog{}, err
	}
	if catalog.Schema != 1 || len(catalog.Releases) > 256 {
		return Catalog{}, errors.New("unsupported plugin catalog")
	}
	seen := make(map[string]bool)
	for _, entry := range catalog.Releases {
		m := entry.Manifest
		parsed, err := url.Parse(entry.URL)
		_, hashErr := hex.DecodeString(entry.SHA256)
		if !pluginID.MatchString(m.ID) || strings.HasPrefix(m.ID, "editorx.") || !version.MatchString(m.Version) ||
			len(entry.SHA256) != 64 || hashErr != nil || entry.Bytes <= 0 || entry.Bytes > MaxPackageBytes ||
			err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
			seen[m.ID+"@"+m.Version] {
			return Catalog{}, fmt.Errorf("invalid release for %s %s", m.ID, m.Version)
		}
		if m.API == API {
			if err = m.Validate(); err != nil {
				return Catalog{}, err
			}
		}
		seen[m.ID+"@"+m.Version] = true
	}
	return catalog, nil
}

var pluginHTTPClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil {
		return errors.New("invalid plugin download redirect")
	}
	return nil
}}

type pluginHTTPStatus int

func (status pluginHTTPStatus) Error() string { return fmt.Sprintf("HTTP %d", int(status)) }

func Fetch(ctx context.Context, address string, maxBytes int64) ([]byte, error) {
	return fetch(ctx, pluginHTTPClient, address, maxBytes, "")
}

func FetchCatalog(ctx context.Context, raw, contents string, key ed25519.PublicKey) (Catalog, error) {
	return fetchCatalog(ctx, pluginHTTPClient, raw, contents, key)
}

func fetchCatalog(ctx context.Context, client *http.Client, raw, contents string, key ed25519.PublicKey) (Catalog, error) {
	request := func(ctx context.Context, address, accept string) (Catalog, error) {
		data, err := fetch(ctx, client, address, MaxCatalogBytes, accept)
		if err != nil {
			return Catalog{}, err
		}
		catalog, err := VerifyCatalog(data, key)
		if err != nil {
			return Catalog{}, fmt.Errorf("%w: %w", ErrCatalogInvalid, err)
		}
		return catalog, nil
	}
	rawContext, cancel := context.WithTimeout(ctx, 5*time.Second)
	catalog, rawErr := request(rawContext, raw, "")
	cancel()
	if rawErr == nil {
		return catalog, nil
	}
	if ctx.Err() != nil {
		return Catalog{}, ctx.Err()
	}
	apiContext, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	catalog, apiErr := request(apiContext, contents, "application/vnd.github.raw+json")
	if apiErr == nil {
		return catalog, nil
	}
	if errors.Is(apiErr, pluginHTTPStatus(http.StatusNotFound)) && !errors.Is(rawErr, ErrCatalogInvalid) {
		return Catalog{}, ErrCatalogNotPublished
	}
	return Catalog{}, errors.Join(rawErr, apiErr)
}

func fetch(ctx context.Context, client *http.Client, address string, maxBytes int64, accept string) ([]byte, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("plugin downloads require HTTPS")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, pluginHTTPStatus(resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return nil, errPluginSizeLimit
	}
	return readLimited(resp.Body, maxBytes)
}

func (r Release) Verify(data []byte) (Package, error) {
	hash := sha256.Sum256(data)
	if int64(len(data)) != r.Bytes || !strings.EqualFold(r.SHA256, hex.EncodeToString(hash[:])) {
		return Package{}, errors.New("plugin package differs from the signed catalog")
	}
	pkg, err := ReadPackage(data)
	if err != nil {
		return Package{}, err
	}
	if !reflect.DeepEqual(pkg.Manifest, r.Manifest) {
		return Package{}, errors.New("plugin metadata differs from the signed catalog")
	}
	return pkg, nil
}

func CompareVersions(a, b string) int {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < min(len(left), len(right)); i++ {
		x, _ := strconv.Atoi(left[i])
		y, _ := strconv.Atoi(right[i])
		if x != y {
			return x - y
		}
	}
	return len(left) - len(right)
}
