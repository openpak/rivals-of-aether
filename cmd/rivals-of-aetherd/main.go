// Command rivals-of-aetherd answers Rivals of Aether's first-party web hosts for
// the Switch build (0100D2700DE7C000) when a console is redirected to OpenPak.
//
// Netplay itself is NEX 4.6.4 over secure PRUDP (prudps, auth via nncs and
// g2a28fb00-lp1.s.n.srv.nintendo.net), served by platforms/switch/games/switch-nex
// (see docs/nex.md). This service handles the developer's HTTP endpoints:
//
//	POST /api/games/start                   match start telemetry (JSON)
//	POST /api/games/finish                  match finish telemetry (JSON)
//	GET  /files/ingame_assets/news_data.txt in-game news version + banner URLs
//	GET  /files/ingame_assets/news0.png     in-game news banner 0 (news0..2.png)
//
// The client dials stats.rivalsofaether.com over plain HTTP and
// www.rivalsofaether.com over HTTPS for news. The service listens on plain HTTP
// behind the TLS terminator. Unknown routes are logged and answered 404.
//
// See docs/protocol.md for the verified wire contract.
package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// Config is the service's env-driven configuration.
type Config struct {
	// Addr serves the telemetry and news endpoints (behind the TLS terminator).
	Addr string
	// HealthAddr serves GET /healthz.
	HealthAddr string
	// NexSecureURL is the switch-nex secure upstream for this title (e.g.
	// prudps://... or https://127.0.0.1:23161). Empty means unconfigured.
	NexSecureURL string
	// NexHealthURL is an optional HTTP health endpoint for the switch-nex
	// listener (for example http://127.0.0.1:23162/healthz).
	NexHealthURL string
	// NexAccessKey is an optional NEX access key loaded strictly from env or
	// file; never hardcoded, logged, or returned over HTTP.
	NexAccessKey string
	// StatsToken optionally enforces the client's X-ROA-STATS-TOKEN header
	// when set via env or file; empty accepts telemetry with any token header.
	StatsToken string
	// NewsDir optionally serves the news CDN files from disk; empty serves 204.
	NewsDir string
	// NXInternalURL/Key point at nx-baas for Nintendo id-token checks.
	NXInternalURL string
	NXInternalKey string
}

func configFromEnv() Config {
	return Config{
		Addr:          envOr("RIVALS_ADDR", ":23570"),
		HealthAddr:    envOr("RIVALS_HEALTH_ADDR", ":23571"),
		NexSecureURL:  strings.TrimSpace(os.Getenv("RIVALS_NEX_SECURE_URL")),
		NexHealthURL:  strings.TrimSpace(os.Getenv("RIVALS_NEX_HEALTH_URL")),
		NexAccessKey:  loadSecret("RIVALS_NEX_ACCESS_KEY", "RIVALS_NEX_ACCESS_KEY_FILE"),
		StatsToken:    loadSecret("RIVALS_STATS_TOKEN", "RIVALS_STATS_TOKEN_FILE"),
		NewsDir:       strings.TrimSpace(os.Getenv("RIVALS_NEWS_DIR")),
		NXInternalURL: envOr("NX_INTERNAL_URL", "http://127.0.0.1:20070"),
		NXInternalKey: firstNonEmpty(os.Getenv("NX_INTERNAL_KEY"), os.Getenv("OPENPAK_INTERNAL_KEY")),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// loadSecret returns a secret from envKey, falling back to reading and trimming
// the file path in fileEnvKey. Never logs the loaded value.
func loadSecret(envKey, fileEnvKey string) string {
	if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
		return v
	}
	if p := strings.TrimSpace(os.Getenv(fileEnvKey)); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			log.Printf("[rivals] warning: failed to read %s: %v", fileEnvKey, err)
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	return ""
}

func main() {
	cfg := configFromEnv()
	s := newServer(cfg)

	healthSrv := &http.Server{
		Addr:              cfg.HealthAddr,
		Handler:           s.newHealthMux(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Printf("[rivals] health on %s", cfg.HealthAddr)
		log.Fatal(healthSrv.ListenAndServe())
	}()

	mainSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           s.newMux(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("[rivals] serving telemetry+news on %s (newsDir=%q nexConfigured=%v statsTokenEnforced=%v)",
		cfg.Addr, cfg.NewsDir, cfg.NexSecureURL != "", cfg.StatsToken != "")
	log.Fatal(mainSrv.ListenAndServe())
}

type server struct {
	newsDir    string
	statsToken string
	nex        *nexConfig
}

func newServer(cfg Config) *server {
	return &server{
		newsDir:    cfg.NewsDir,
		statsToken: cfg.StatsToken,
		nex:        newNexConfig(cfg),
	}
}

func (s *server) newHealthMux() *http.ServeMux {
	h := http.NewServeMux()
	h.HandleFunc("/healthz", s.healthz)
	return h
}

func (s *server) newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/games/start", s.telemetryStart)
	mux.HandleFunc("/api/games/finish", s.telemetryFinish)
	mux.HandleFunc("/files/ingame_assets/", s.news)
	mux.HandleFunc("/v1/nex/status", s.nexStatus)
	mux.HandleFunc("/", s.unknown)
	return mux
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	nexOK, _ := s.nex.status()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":         "ok",
		"service":        "rivals-of-aetherd",
		"nex_configured": nexOK,
		"news_staged":    s.hasStagedNews(),
	})
}

func (s *server) unknown(w http.ResponseWriter, r *http.Request) {
	n, _ := io.Copy(io.Discard, io.LimitReader(r.Body, maxTelemetryBodyBytes))
	log.Printf("[rivals] !! unhandled %s %s body=%d", r.Method, r.URL.Path, n)
	http.NotFound(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeStub(w http.ResponseWriter, missing string) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{
		"error":   "not_implemented",
		"missing": missing,
	})
}
