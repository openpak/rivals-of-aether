package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	newsAssetPrefix = "/files/ingame_assets/"
	newsSlotCount   = 3
)

// allowedNewsFiles enumerates the verified news CDN filenames fetched by the
// Switch client (news_data.txt plus news0.png..news2.png, and legacy "news").
var allowedNewsFiles = map[string]string{
	"news_data.txt": "text/plain; charset=utf-8",
	"news0.png":     "image/png",
	"news1.png":     "image/png",
	"news2.png":     "image/png",
	"news":          "application/octet-stream",
}

// NewsFeed represents the client's 4-line news_data.txt payload:
//   - Line 1: numeric revision string (client extracts digits via string_digits)
//   - Lines 2..4: optional click-through URLs for slots 0..2 (client accepts
//     only lines starting with "http" or "www.", clearing all others).
type NewsFeed struct {
	Version string
	URLs    [newsSlotCount]string
}

// ParseNewsData parses a news_data.txt body using the client's exact rules.
func ParseNewsData(raw string) (NewsFeed, error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) == 0 {
		return NewsFeed{}, errors.New("empty news_data.txt")
	}
	version := extractDigits(lines[0])
	if version == "" {
		return NewsFeed{}, errors.New("news_data.txt line 1 must contain numeric version digits")
	}
	var feed NewsFeed
	feed.Version = version
	for i := 0; i < newsSlotCount; i++ {
		if i+1 < len(lines) {
			line := strings.TrimSpace(lines[i+1])
			if isAllowedNewsURL(line) {
				feed.URLs[i] = line
			}
		}
	}
	return feed, nil
}

// FormatNewsData renders a NewsFeed into the 4-line \n-delimited text format
// expected by the client.
func FormatNewsData(feed NewsFeed) (string, error) {
	version := extractDigits(feed.Version)
	if version == "" {
		return "", errors.New("news feed version must contain digits")
	}
	var b strings.Builder
	b.WriteString(version)
	b.WriteByte('\n')
	for i := 0; i < newsSlotCount; i++ {
		u := strings.TrimSpace(feed.URLs[i])
		if u != "" {
			if !isAllowedNewsURL(u) {
				return "", errors.New("news slot URL must start with http or www.")
			}
			b.WriteString(u)
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func extractDigits(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func isAllowedNewsURL(s string) bool {
	return strings.HasPrefix(s, "http") || strings.HasPrefix(s, "www.")
}

func (s *server) hasStagedNews() bool {
	if s.newsDir == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(s.newsDir, "news_data.txt"))
	return err == nil && !fi.IsDir()
}

// news serves the in-game news CDN assets under /files/ingame_assets/.
// The client requests news_data.txt?=<cachebuster> and, when http_status == 200
// with a new version, fetches news0.png..news2.png?=<version>.
// With RIVALS_NEWS_DIR unset or the file unstaged, 204 No Content tells the
// client cleanly that no news is staged.
func (s *server) news(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}

	rel := strings.TrimPrefix(r.URL.Path, newsAssetPrefix)
	contentType, allowed := allowedNewsFiles[rel]
	if !allowed || strings.Contains(rel, "/") || strings.Contains(rel, "\\") {
		http.NotFound(w, r)
		return
	}

	if s.newsDir != "" {
		p := filepath.Join(s.newsDir, rel)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			log.Printf("[rivals] news %s -> %s (%d bytes)", r.URL.Path, rel, fi.Size())
			w.Header().Set("Content-Type", contentType)
			if rel == "news_data.txt" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			http.ServeFile(w, r, p)
			return
		}
	}

	log.Printf("[rivals] news %s -> 204 (nothing staged)", r.URL.Path)
	w.WriteHeader(http.StatusNoContent)
}
