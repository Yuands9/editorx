package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yuands9/editorx/internal/plugins"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	source := flag.String("candidate", "", "reviewed package URL")
	expectedHash := flag.String("sha", "", "reviewed SHA-256")
	id := flag.String("id", "", "reviewed plugin identifier")
	version := flag.String("version", "", "reviewed version")
	notes := flag.String("notes", "", "release notes")
	keyPath := flag.String("public-key", "", "client public key")
	catalogPath := flag.String("catalog", "", "path to the signed marketplace catalog")
	out := flag.String("output", "", "destination of the reviewed package")
	repository := flag.String("repository", "", "GitHub owner/repository")
	flag.Parse()

	incoming, err := url.Parse(*source)
	if err != nil || incoming.Scheme != "https" || incoming.Host != "github.com" ||
		!(strings.HasPrefix(incoming.Path, "/user-attachments/files/") || strings.Contains(incoming.Path, "/releases/download/")) {
		return errors.New("use a GitHub attachment or GitHub Release URL")
	}
	data, err := plugins.Fetch(context.Background(), *source, plugins.MaxPackageBytes)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(data)
	sha := hex.EncodeToString(hash[:])
	if !strings.EqualFold(*expectedHash, sha) {
		return errors.New("candidate SHA-256 differs from the reviewed package")
	}
	pkg, err := plugins.ReadPackage(data)
	if err != nil {
		return err
	}
	if pkg.Manifest.ID != *id || pkg.Manifest.Version != *version || len(*notes) > 4096 {
		return errors.New("candidate identity differs from the reviewed identifier/version, or notes are too long")
	}

	keyFile, err := os.ReadFile(*keyPath)
	if err != nil {
		return err
	}
	pinned, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(keyFile)))
	if err != nil {
		return err
	}
	block, _ := pem.Decode([]byte(os.Getenv("EDITORX_PLUGIN_SIGNING_KEY")))
	if block == nil {
		return errors.New("EDITORX_PLUGIN_SIGNING_KEY must be an Ed25519 PKCS#8 PEM key")
	}
	signingKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	private, ok := signingKey.(ed25519.PrivateKey)
	if !ok || !private.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(pinned)) {
		return errors.New("signing key differs from the key shipped in EditorX")
	}

	catalog := plugins.Catalog{Schema: 1}
	existing, err := os.ReadFile(*catalogPath)
	if err == nil {
		catalog, err = plugins.VerifyCatalog(existing, ed25519.PublicKey(pinned))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tag := "plugin-" + *id + "-v" + *version
	asset := tag + ".editorx-plugin"
	release := plugins.Release{Manifest: pkg.Manifest,
		URL: "https://github.com/" + *repository + "/releases/download/" + tag + "/" + asset, SHA256: sha, Bytes: int64(len(data)), Notes: *notes}
	for _, published := range catalog.Releases {
		if published.Manifest.ID == *id && published.Manifest.Version == *version {
			if published.SHA256 != sha {
				return errors.New("this plugin version is already published with different bytes")
			}
			return os.WriteFile(filepath.Join(*out, asset), data, 0600)
		}
	}
	catalog.Releases = append(catalog.Releases, release)
	slices.SortFunc(catalog.Releases, func(a, b plugins.Release) int {
		if diff := strings.Compare(a.Manifest.ID, b.Manifest.ID); diff != 0 {
			return diff
		}
		return plugins.CompareVersions(b.Manifest.Version, a.Manifest.Version)
	})
	payload, err := json.Marshal(catalog)
	if err != nil {
		return err
	}
	envelope, err := json.MarshalIndent(struct {
		Payload   []byte `json:"payload"`
		Signature []byte `json:"signature"`
	}{payload, ed25519.Sign(private, payload)}, "", "  ")
	if err != nil {
		return err
	}
	if _, err = plugins.VerifyCatalog(envelope, ed25519.PublicKey(pinned)); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(*out, asset), data, 0600); err != nil {
		return err
	}
	return os.WriteFile(*catalogPath, append(envelope, '\n'), 0644)
}
