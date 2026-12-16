package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

const openVSX = "https://open-vsx.org"
const boopRevision = "5cf6914381f6ed6ef004c3a7d470f241a248fcb6"

type BoopScript struct {
	ID, Name, Author, Path, SHA256 string
}

var BoopScripts = []BoopScript{
	{"join-lines", "Join Lines", "riesentoaster", "Scripts/JoinLines.js", "a7da90c96b8af5f6a58321fcf71671dcb08973c03edb789ee9d2f86d58573a26"},
	{"remove-duplicates", "Remove Duplicate Lines", "andipaetzold", "Boop/Boop/scripts/RemoveDuplicates.js", "be5d8904e845e8dcaf38d73b18219a777a3e58aa6bfde60a475bc4003ea97d3b"},
	{"url-decode", "URL Decode", "Ivan", "Boop/Boop/scripts/URLDecode.js", "ac4cfe9ed0f704a03a09ca2331f5995fe781411d1340d78adf6ba5f5a0f1a5fa"},
	{"url-encode", "URL Encode", "Ivan", "Boop/Boop/scripts/URLEncode.js", "34087b7a8f827988266a5df3a98db4c2867f5c601db6657826d9a673b96fe805"},
}

func (script BoopScript) Download(ctx context.Context) (Package, error) {
	data, err := Fetch(ctx, "https://raw.githubusercontent.com/IvanMathy/Boop/"+boopRevision+"/"+script.Path, MaxTextBytes)
	if err != nil {
		return Package{}, err
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != script.SHA256 {
		return Package{}, errors.New("Boop script checksum mismatch")
	}
	const adapter = `
function run(input) {
  const state = {
    text: input.selection,
    get selection() { return this.text; },
    set selection(value) { this.text = value; },
    postInfo() {},
    postError(message) { throw new Error(String(message)); }
  };
  main(state);
  return state.text;
}
`
	return Package{
		Manifest: Manifest{
			ID: "boop." + script.ID, Name: script.Name, Version: "1.0.0", API: API,
			Description: "Boop · " + script.Author + " · MIT",
			Permissions: []string{"selection.read", "selection.write"},
			Commands:    []Command{{ID: script.ID, Title: script.Name, Script: "boop.js"}},
		},
		Scripts: map[string]string{"boop.js": string(data) + adapter},
	}, nil
}

type VSXEntry struct {
	Namespace   string            `json:"namespace"`
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Version     string            `json:"version"`
	Description string            `json:"description"`
	Files       map[string]string `json:"files"`
}

func (entry VSXEntry) ID() string {
	return strings.ToLower(entry.Namespace + "." + entry.Name)
}

func SearchOpenVSX(ctx context.Context, query string) ([]VSXEntry, error) {
	data, err := Fetch(ctx, openVSX+"/api/-/search?size=30&query="+url.QueryEscape(query), MaxCatalogBytes)
	if err != nil {
		return nil, err
	}
	var result struct {
		Extensions []VSXEntry `json:"extensions"`
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result.Extensions, nil
}

func DownloadOpenVSX(ctx context.Context, entry VSXEntry) ([]byte, error) {
	address, err := url.Parse(entry.Files["download"])
	if err != nil || address.Scheme != "https" || address.Host != "open-vsx.org" ||
		address.User != nil || !strings.HasPrefix(address.Path, "/api/"+entry.Namespace+"/"+entry.Name+"/") ||
		!strings.HasSuffix(address.Path, ".vsix") || !pluginID.MatchString(entry.ID()) {
		return nil, errors.New("invalid Open VSX download URL")
	}
	return Fetch(ctx, address.String(), maxVSIXBytes)
}
