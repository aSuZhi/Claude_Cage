package hostbridge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Market is a published list of plugins and where their archives live.
type Market struct {
	// IndexURL is the list. ArchivePrefix is what every archive address in it
	// must start with, so the list cannot point anywhere else.
	IndexURL      string
	ArchivePrefix string
	// IconPrefix is what a plugin's picture address must start with.
	IconPrefix string
}

// CommunityMarket has no online source in this distribution.
var CommunityMarket Market

var ErrMarketDisabled = errors.New("此构建已关闭在线插件市场")

// MarketEntry is one plugin in the list.
type MarketEntry struct {
	Name        string                   `json:"name"`
	DisplayName string                   `json:"displayName,omitempty"`
	Version     string                   `json:"version"`
	Description string                   `json:"description"`
	Author      *MarketAuthor            `json:"author,omitempty"`
	I18n        map[string]LocalizedText `json:"i18n,omitempty"`
	Platforms   []string                 `json:"platforms,omitempty"`
	Permissions []string                 `json:"permissions"`
	Categories  []string                 `json:"categories,omitempty"`
	// Kind, Engines and Contributes repeat the plugin's manifest. Kind is
	// host when the list leaves it out.
	Kind        string       `json:"kind,omitempty"`
	Engines     *Engines     `json:"engines,omitempty"`
	Contributes *Contributes `json:"contributes,omitempty"`
	// Target is the system and processor this archive is for, as Target
	// gives it. Empty means any.
	Target  string `json:"target,omitempty"`
	Archive string `json:"archive"`
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
	// Icon is the address of the plugin's picture, if it has one.
	Icon string `json:"icon,omitempty"`
	// Runtime names the runtime program the plugin uses (such as python3, node,
	// npx, uv or powershell), when the list includes it. Only shown, never acted on.
	Runtime string `json:"runtime,omitempty"`
	// Source names the open-source project the plugin is built on, when it
	// is. It is only shown, never acted on.
	Source *Source `json:"source,omitempty"`
	// AllPlatforms collects the union of declared platforms across all target
	// entries of the same plugin in the market list, for display. Empty means
	// all platforms (darwin, linux, windows).
	AllPlatforms []string `json:"-"`
}

// Source is the project a plugin packages or builds on.
type Source struct {
	Project string `json:"project"`
	Version string `json:"version,omitempty"`
	// License is an SPDX expression, as MIT or Apache-2.0.
	License string `json:"license,omitempty"`
	// URL is the project's https home page.
	URL string `json:"url,omitempty"`
}

// MarketAuthor is the attribution published by the market for a listing.
type MarketAuthor struct {
	Name     string `json:"name"`
	Official bool   `json:"official,omitempty"`
}

// LocalizedText is a plugin's display name and description in one language.
type LocalizedText struct {
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
}

// I18nFile is the optional translation table kept beside plugin.json.
const (
	I18nFile  = "i18n.json"
	I18nLimit = 256 << 10
)

var localeTag = regexp.MustCompile(`^[a-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$`)

func plainText(text string, limit int) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > limit || strings.ContainsFunc(trimmed, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", false
	}
	return trimmed, true
}

func sanitizeI18n(raw map[string]LocalizedText) map[string]LocalizedText {
	if len(raw) == 0 {
		return nil
	}
	clean := make(map[string]LocalizedText, len(raw))
	for code, entry := range raw {
		if !localeTag.MatchString(code) || len(code) > 20 {
			continue
		}
		var item LocalizedText
		if name, ok := plainText(entry.DisplayName, 80); ok {
			item.DisplayName = name
		}
		if desc, ok := plainText(entry.Description, 600); ok {
			item.Description = desc
		}
		if item.DisplayName == "" && item.Description == "" {
			continue
		}
		clean[code] = item
	}
	if len(clean) == 0 {
		return nil
	}
	return clean
}

// LoadI18n reads the optional i18n.json inside an installed plugin folder.
// Missing, linked or malformed files yield nil so plugins still load cleanly.
func LoadI18n(dir string) map[string]LocalizedText {
	file := filepath.Join(dir, I18nFile)
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > I18nLimit {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var raw map[string]LocalizedText
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	return sanitizeI18n(raw)
}

// FetchIcon downloads the entry's picture and returns it with its media type.
func (m Market) FetchIcon(context.Context, *http.Client, MarketEntry) ([]byte, string, error) {
	return nil, "", ErrMarketDisabled
}

// Supported reports whether the plugin runs on this system.
func (e MarketEntry) Supported() bool {
	return Manifest{Platforms: e.Platforms}.Supported() && (e.Target == "" || e.Target == Target(e.Kind))
}

// EngineSatisfied reports whether the application at version can run it.
func (e MarketEntry) EngineSatisfied(version string) bool {
	return Manifest{Engines: e.Engines, Contributes: e.Contributes}.EngineSatisfied(version)
}

const (
	marketArchiveLimit = 20 << 20
	// What an archive may unpack to.
	marketUnpackedLimit = 100 << 20
	marketFileLimit     = 2000
)

// Fetch reads the list. Entries that are not well formed are left out.
func (m Market) Fetch(context.Context, *http.Client) ([]MarketEntry, error) {
	return nil, ErrMarketDisabled
}

// Install downloads the entry's archive, checks it against the digest in the
// list and unpacks it into the plugin's own folder under dir. It never
// replaces a folder that is already there.
func (m Market) Install(context.Context, *http.Client, MarketEntry, string) error {
	return ErrMarketDisabled
}

// unpackPlugin writes the archive's files under into. Everything must be a
// plain file or folder inside the folder called name.
func unpackPlugin(data []byte, name, into string) error {
	compressed, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	archive := tar.NewReader(compressed)
	var total int64
	files := 0
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		clean := path.Clean(header.Name)
		if clean != header.Name && clean+"/" != header.Name || path.IsAbs(clean) || strings.Contains(clean, "\\") ||
			clean != name && !strings.HasPrefix(clean, name+"/") || slices.Contains(strings.Split(clean, "/"), "..") {
			return fmt.Errorf("the plugin archive holds an unexpected path %q", header.Name)
		}
		to := filepath.Join(into, filepath.FromSlash(clean))
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			files++
			total += header.Size
			if files > marketFileLimit || header.Size < 0 || total > marketUnpackedLimit {
				return errors.New("the plugin archive is too large")
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
			file, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
			if err != nil {
				return err
			}
			_, err = io.CopyN(file, archive, header.Size)
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("the plugin archive holds %q, which is neither a file nor a folder", header.Name)
		}
	}
	return nil
}
