package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestTelemetryStartAndFinishAccepted(t *testing.T) {
	s := newServer(Config{})
	mux := s.newMux()

	cases := []struct {
		name string
		path string
		body string
	}{
		{
			name: "start_2p_strings",
			path: "/api/games/start",
			body: `{"version":"2.0.0","connect_type":"nex","player1_name":"Alice","player2_name":"Bob"}`,
		},
		{
			name: "start_numeric_scalars",
			path: "/api/games/start",
			body: `{"version":2.0,"connect_type":1,"player1_name":"P1","player2_name":"P2","player3_name":"P3","player4_name":"P4"}`,
		},
		{
			name: "finish_full_payload",
			path: "/api/games/finish",
			body: `{"version":"2.0.0","connect_type":2,"player1_name":"Alice","player2_name":"Bob","player1_char":0,"player2_char":5,"stage":3,"match_time":142,"player1_elo":1200,"player2_elo":1185,"player1_icon":1,"player2_icon":4,"winning_player":1}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Cache-Control", "max-age=0")
			req.Header.Set(statsTokenHeader, "client-token")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("POST %s: got %d (%s), want 200", tc.path, w.Code, w.Body.String())
			}
			if strings.TrimSpace(w.Body.String()) != "{}" {
				t.Fatalf("POST %s: got body %q, want {}", tc.path, w.Body.String())
			}
		})
	}
}

func TestTelemetryValidationAndMethods(t *testing.T) {
	s := newServer(Config{})
	mux := s.newMux()

	for _, path := range []string{"/api/games/start", "/api/games/finish"} {
		// Non-POST rejected with 405.
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: got %d, want 405", path, w.Code)
		}

		// Invalid JSON rejected with 400.
		for _, bad := range []string{"", "not json", "[]", `{"version":{}}`, `{"a":1}{"b":2}`} {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(bad)))
			if w.Code != http.StatusBadRequest {
				t.Errorf("POST %s body=%q: got %d, want 400", path, bad, w.Code)
			}
		}

		// Oversized body rejected with 413.
		big := `{"version":"` + strings.Repeat("a", maxTelemetryBodyBytes) + `"}`
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(big)))
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("POST %s oversized: got %d, want 413", path, w.Code)
		}
	}
}

func TestTelemetryOptionalStatsToken(t *testing.T) {
	s := newServer(Config{StatsToken: "expected-secret-token"})
	mux := s.newMux()

	// Missing token -> 401.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/games/start", strings.NewReader(`{"version":"2.0"}`)))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: got %d, want 401", w.Code)
	}

	// Wrong token -> 401.
	req := httptest.NewRequest(http.MethodPost, "/api/games/start", strings.NewReader(`{"version":"2.0"}`))
	req.Header.Set(statsTokenHeader, "wrong")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: got %d, want 401", w.Code)
	}

	// Matching token -> 200.
	req = httptest.NewRequest(http.MethodPost, "/api/games/finish", strings.NewReader(`{"version":"2.0","winning_player":2}`))
	req.Header.Set(statsTokenHeader, "expected-secret-token")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("matching token: got %d, want 200", w.Code)
	}
}

func TestNewsEmptyWhenNothingStaged(t *testing.T) {
	s := newServer(Config{})
	mux := s.newMux()
	targets := []string{
		"/files/ingame_assets/news_data.txt?=12345",
		"/files/ingame_assets/news0.png?=1",
		"/files/ingame_assets/news1.png?=1",
		"/files/ingame_assets/news2.png?=1",
		"/files/ingame_assets/news",
	}
	for _, target := range targets {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		if w.Code != http.StatusNoContent {
			t.Errorf("GET %s: got %d, want 204", target, w.Code)
		}
	}
}

func TestNewsServedFromDirAndAllowlist(t *testing.T) {
	dir := t.TempDir()
	feedBody, err := FormatNewsData(NewsFeed{
		Version: "20261223",
		URLs: [newsSlotCount]string{
			"https://openpak.org/news/rivals",
			"www.openpak.org/events",
			"",
		},
	})
	if err != nil {
		t.Fatalf("FormatNewsData: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "news_data.txt"), []byte(feedBody), 0o644); err != nil {
		t.Fatal(err)
	}
	pngStub := []byte("\x89PNG\r\n\x1a\n")
	if err := os.WriteFile(filepath.Join(dir, "news0.png"), pngStub, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newServer(Config{NewsDir: dir})
	mux := s.newMux()

	// news_data.txt with cache-buster query string.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/files/ingame_assets/news_data.txt?=98765", nil))
	if w.Code != http.StatusOK || w.Body.String() != feedBody {
		t.Fatalf("news_data.txt: got %d %q, want 200 %q", w.Code, w.Body.String(), feedBody)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("news_data.txt Content-Type=%q, want text/plain", ct)
	}

	// news0.png with version query string.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/files/ingame_assets/news0.png?=20261223", nil))
	if w.Code != http.StatusOK || w.Body.String() != string(pngStub) {
		t.Fatalf("news0.png: got %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("news0.png Content-Type=%q, want image/png", ct)
	}

	// Unstaged news1.png -> 204.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/files/ingame_assets/news1.png?=20261223", nil))
	if w.Code != http.StatusNoContent {
		t.Errorf("unstaged news1.png: got %d, want 204", w.Code)
	}

	// Disallowed filenames and traversal attempts -> 404 (or mux 307 redirect to non-matching path).
	for _, bad := range []string{
		"/files/ingame_assets/news3.png",
		"/files/ingame_assets/secret.txt",
		"/files/ingame_assets/sub/news0.png",
		"/files/ingame_assets/../news_data.txt",
	} {
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, bad, nil))
		if w.Code != http.StatusNotFound && w.Code != http.StatusTemporaryRedirect && w.Code != http.StatusMovedPermanently {
			t.Errorf("GET %s via mux: got %d, want 404/307", bad, w.Code)
		}
		// Direct handler call (bypassing ServeMux path cleaning) must always 404.
		wDirect := httptest.NewRecorder()
		s.news(wDirect, httptest.NewRequest(http.MethodGet, bad, nil))
		if wDirect.Code != http.StatusNotFound {
			t.Errorf("GET %s direct: got %d, want 404", bad, wDirect.Code)
		}
	}

	// Non-GET/HEAD -> 405.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/files/ingame_assets/news_data.txt", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST news_data.txt: got %d, want 405", w.Code)
	}
}

func TestParseAndFormatNewsData(t *testing.T) {
	raw := "v42\r\nhttps://openpak.org/a\r\nnot-a-link\r\nwww.openpak.org/c\r\n"
	feed, err := ParseNewsData(raw)
	if err != nil {
		t.Fatalf("ParseNewsData: %v", err)
	}
	if feed.Version != "42" {
		t.Fatalf("version=%q, want 42", feed.Version)
	}
	if feed.URLs[0] != "https://openpak.org/a" || feed.URLs[1] != "" || feed.URLs[2] != "www.openpak.org/c" {
		t.Fatalf("unexpected URLs: %#v", feed.URLs)
	}

	formatted, err := FormatNewsData(feed)
	if err != nil {
		t.Fatalf("FormatNewsData: %v", err)
	}
	want := "42\nhttps://openpak.org/a\n\nwww.openpak.org/c\n"
	if formatted != want {
		t.Fatalf("FormatNewsData=%q, want %q", formatted, want)
	}

	if _, err := ParseNewsData("no-digits-here\n"); err == nil {
		t.Fatal("expected error for non-numeric version line")
	}
	if _, err := FormatNewsData(NewsFeed{Version: "1", URLs: [3]string{"ftp://bad"}}); err == nil {
		t.Fatal("expected error for non-http/www URL")
	}
}

func TestNexStatusUnconfiguredAndConfigured(t *testing.T) {
	// Unconfigured -> 501 missing nex-secure-url.
	s := newServer(Config{})
	mux := s.newMux()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/nex/status", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured nex/status: got %d, want 501", w.Code)
	}
	var stub map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &stub); err != nil {
		t.Fatal(err)
	}
	if stub["missing"] != "nex-secure-url" {
		t.Fatalf("missing=%q, want nex-secure-url", stub["missing"])
	}

	// Invalid URL scheme -> 501 invalid-nex-secure-url.
	sBad := newServer(Config{NexSecureURL: "ftp://example.invalid"})
	w = httptest.NewRecorder()
	sBad.newMux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/nex/status", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("invalid url nex/status: got %d, want 501", w.Code)
	}

	// Configured with healthy upstream probe and access key (must never leak key).
	probeOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer probeOK.Close()

	const syntheticKey = "deadbeef-test-only"
	sOK := newServer(Config{
		NexSecureURL: "prudps://127.0.0.1:23161",
		NexHealthURL: probeOK.URL,
		NexAccessKey: syntheticKey,
	})
	w = httptest.NewRecorder()
	sOK.newMux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/nex/status", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("configured nex/status: got %d (%s), want 200", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), syntheticKey) {
		t.Fatal("nex/status leaked raw access key")
	}
	var got nexStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.GameServerID != "2a28fb00" || got.AuthHost != nexAuthHost || got.StationScheme != "prudps" {
		t.Fatalf("unexpected nex metadata: %+v", got)
	}
	if !got.AccessKeyConfigured || got.UpstreamHealthy == nil || !*got.UpstreamHealthy {
		t.Fatalf("expected key configured and upstream healthy: %+v", got)
	}

	// Unhealthy upstream probe -> 503 degraded.
	probeFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer probeFail.Close()

	sFail := newServer(Config{
		NexSecureURL: "prudps://127.0.0.1:23161",
		NexHealthURL: probeFail.URL,
	})
	w = httptest.NewRecorder()
	sFail.newMux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/nex/status", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unhealthy upstream nex/status: got %d, want 503", w.Code)
	}
}

func TestHealthzAndUnknown(t *testing.T) {
	s := newServer(Config{NexSecureURL: "prudps://127.0.0.1:23161"})

	w := httptest.NewRecorder()
	s.newHealthMux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /healthz: got %d, want 200", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" || body["service"] != "rivals-of-aetherd" || body["nex_configured"] != true {
		t.Fatalf("unexpected healthz payload: %+v", body)
	}

	w = httptest.NewRecorder()
	s.newMux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/does-not-exist", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown route: got %d, want 404", w.Code)
	}
}

func TestConfigEnvAndFileSecrets(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "nex.key")
	tokFile := filepath.Join(dir, "stats.tok")
	if err := os.WriteFile(keyFile, []byte("file-nex-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokFile, []byte("  file-stats-tok \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("RIVALS_ADDR", "")
	t.Setenv("RIVALS_HEALTH_ADDR", "")
	t.Setenv("RIVALS_NEX_ACCESS_KEY", "")
	t.Setenv("RIVALS_NEX_ACCESS_KEY_FILE", keyFile)
	t.Setenv("RIVALS_STATS_TOKEN", "")
	t.Setenv("RIVALS_STATS_TOKEN_FILE", tokFile)

	cfg := configFromEnv()
	if cfg.Addr != ":23570" || cfg.HealthAddr != ":23571" {
		t.Fatalf("defaults: addr=%q health=%q", cfg.Addr, cfg.HealthAddr)
	}
	if cfg.NexAccessKey != "file-nex-key" || cfg.StatsToken != "file-stats-tok" {
		t.Fatalf("file secrets not loaded/trimmed properly")
	}

	t.Setenv("RIVALS_ADDR", ":9999")
	if cfg := configFromEnv(); cfg.Addr != ":9999" {
		t.Fatalf("RIVALS_ADDR override: got %q", cfg.Addr)
	}
}

func TestConcurrentRequestsRaceSafe(t *testing.T) {
	s := newServer(Config{NexSecureURL: "prudps://127.0.0.1:23161"})
	mux := s.newMux()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/games/start", strings.NewReader(`{"version":"2.0","connect_type":1,"player1_name":"a","player2_name":"b"}`)))
			if w.Code != http.StatusOK {
				t.Errorf("concurrent start: %d", w.Code)
			}
		}()
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/files/ingame_assets/news_data.txt?=1", nil))
			if w.Code != http.StatusNoContent {
				t.Errorf("concurrent news: %d", w.Code)
			}
		}()
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/nex/status", nil))
			if w.Code != http.StatusOK {
				t.Errorf("concurrent nex/status: %d", w.Code)
			}
		}()
	}
	wg.Wait()
}
