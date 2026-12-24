package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const openVSX = "https://open-vsx.org"
const boopRevision = "5cf6914381f6ed6ef004c3a7d470f241a248fcb6"

type BoopScript struct {
	ID, Name, Author, Description, Path, SHA256 string
}

var BoopScripts = []BoopScript{
	{"join-lines", "Join Lines", "riesentoaster", "将选中的多行文本合并为一行。", "Scripts/JoinLines.js", "a7da90c96b8af5f6a58321fcf71671dcb08973c03edb789ee9d2f86d58573a26"},
	{"remove-duplicates", "Remove Duplicate Lines", "andipaetzold", "移除选区里的重复行，保留首次出现的内容。", "Boop/Boop/scripts/RemoveDuplicates.js", "be5d8904e845e8dcaf38d73b18219a777a3e58aa6bfde60a475bc4003ea97d3b"},
	{"url-decode", "URL Decode", "Ivan", "将 URL 百分号编码解码为原始文本。", "Boop/Boop/scripts/URLDecode.js", "ac4cfe9ed0f704a03a09ca2331f5995fe781411d1340d78adf6ba5f5a0f1a5fa"},
	{"url-encode", "URL Encode", "Ivan", "将选中文本转换为 URL 百分号编码。", "Boop/Boop/scripts/URLEncode.js", "34087b7a8f827988266a5df3a98db4c2867f5c601db6657826d9a673b96fe805"},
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
	Namespace     string            `json:"namespace"`
	Name          string            `json:"name"`
	DisplayName   string            `json:"displayName"`
	Version       string            `json:"version"`
	Description   string            `json:"description"`
	AverageRating *float64          `json:"averageRating"`
	ReviewCount   int               `json:"reviewCount"`
	DownloadCount int               `json:"downloadCount"`
	Files         map[string]string `json:"files"`
}

func (entry VSXEntry) ID() string {
	return strings.ToLower(entry.Namespace + "." + entry.Name)
}

type VSXPage struct {
	Offset     int        `json:"-"`
	Total      int        `json:"totalSize"`
	Extensions []VSXEntry `json:"extensions"`
}

type VSXDetails struct {
	VSXEntry
	PublishedBy struct {
		FullName  string `json:"fullName"`
		LoginName string `json:"loginName"`
	} `json:"publishedBy"`
	License    string   `json:"license"`
	Categories []string `json:"categories"`
}

var vsxName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
var vsxVersion = regexp.MustCompile(`^[0-9][a-zA-Z0-9.+-]{0,127}$`)

func SearchOpenVSX(ctx context.Context, query string, offset, size int) (VSXPage, error) {
	if offset < 0 || size < 1 || size > 30 {
		return VSXPage{}, errors.New("invalid Open VSX page")
	}
	values := url.Values{"query": {query}, "offset": {strconv.Itoa(offset)}, "size": {strconv.Itoa(size)}}
	if query == "" {
		values.Set("sortBy", "downloadCount")
		values.Set("sortOrder", "desc")
	}
	data, err := Fetch(ctx, openVSX+"/api/-/search?"+values.Encode(), MaxCatalogBytes)
	if err != nil {
		return VSXPage{}, err
	}
	var result VSXPage
	if err = json.Unmarshal(data, &result); err != nil {
		return VSXPage{}, err
	}
	if result.Extensions == nil || result.Total < len(result.Extensions) || len(result.Extensions) > size {
		return VSXPage{}, errors.New("invalid Open VSX search response")
	}
	// The public registry can return offset=0 even when it serves a later page.
	result.Offset = offset
	return result, nil
}

func OpenVSXDetails(ctx context.Context, entry VSXEntry) (VSXDetails, error) {
	if !vsxName.MatchString(entry.Namespace) || !vsxName.MatchString(entry.Name) || !vsxVersion.MatchString(entry.Version) {
		return VSXDetails{}, errors.New("invalid Open VSX extension identity")
	}
	address := openVSX + "/api/" + entry.Namespace + "/" + entry.Name + "/" + url.PathEscape(entry.Version)
	data, err := Fetch(ctx, address, MaxCatalogBytes)
	if err != nil {
		return VSXDetails{}, err
	}
	var detail VSXDetails
	if err := json.Unmarshal(data, &detail); err != nil {
		return VSXDetails{}, err
	}
	if detail.ID() != entry.ID() || detail.Version != entry.Version {
		return VSXDetails{}, errors.New("Open VSX returned a different extension")
	}
	return detail, nil
}

func OpenVSXIcon(ctx context.Context, entry VSXEntry) ([]byte, error) {
	address, err := url.Parse(entry.Files["icon"])
	if err != nil || address.Scheme != "https" || address.Host != "open-vsx.org" || address.User != nil ||
		!vsxName.MatchString(entry.Namespace) || !vsxName.MatchString(entry.Name) ||
		!strings.HasPrefix(address.Path, "/api/"+entry.Namespace+"/"+entry.Name+"/") ||
		!strings.Contains(address.Path, "/file/") || path.Clean(address.Path) != address.Path {
		return nil, errors.New("invalid Open VSX icon URL")
	}
	client := *pluginHTTPClient
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil ||
			req.URL.Host != "open-vsx.org" && req.URL.Host != "openvsx.eclipsecontent.org" {
			return errors.New("invalid Open VSX icon redirect")
		}
		return nil
	}
	return fetch(ctx, &client, address.String(), 512<<10, "")
}

func DownloadOpenVSX(ctx context.Context, entry VSXEntry) ([]byte, error) {
	address, err := url.Parse(entry.Files["download"])
	if err != nil || address.Scheme != "https" || address.Host != "open-vsx.org" ||
		address.User != nil || !strings.HasPrefix(address.Path, "/api/"+entry.Namespace+"/"+entry.Name+"/") ||
		!strings.HasSuffix(address.Path, ".vsix") || !pluginID.MatchString(entry.ID()) {
		return nil, errors.New("invalid Open VSX download URL")
	}
	data, err := Fetch(ctx, address.String(), maxVSIXBytes)
	if errors.Is(err, errPluginSizeLimit) {
		return nil, ErrVSIXPackageTooLarge
	}
	return data, err
}
