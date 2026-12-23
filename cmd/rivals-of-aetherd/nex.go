package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Verified NEX 4.6.4 metadata for Rivals of Aether (Switch 0100D2700DE7C000).
// Netplay itself is served by platforms/switch/games/switch-nex (see docs/nex.md);
// this package tracks upstream configuration and health without performing PRUDP
// I/O or embedding any NEX access key.
const (
	nexTitleID        = "0100D2700DE7C000"
	nexGameServerID   = uint32(0x2A28FB00) // 707328768
	nexGameServerHex  = "2a28fb00"
	nexAuthHost       = "g2a28fb00-lp1.s.n.srv.nintendo.net"
	nexVersion        = "4.6.4"
	nexStationScheme  = "prudps"
	nexDefaultPort    = 23160
	nexLoginTimeoutMS = 60000
)

var nexActiveProtocols = []string{
	"NATTraversal(0x03)",
	"Matchmaking(0x15)",
	"MatchmakeProtocol2(0x32)",
	"MatchmakeExtension(0x6d)",
	"Ranking2(0x7a)",
}

type nexConfig struct {
	secureURL           string
	healthURL           string
	accessKeyConfigured bool
	httpClient          *http.Client
}

func newNexConfig(cfg Config) *nexConfig {
	return &nexConfig{
		secureURL:           cfg.NexSecureURL,
		healthURL:           cfg.NexHealthURL,
		accessKeyConfigured: cfg.NexAccessKey != "",
		httpClient:          &http.Client{Timeout: 3 * time.Second},
	}
}

// status reports whether the switch-nex upstream configuration is valid.
// Access keys are held by switch-nex (never hardcoded here); ok=false names
// what is missing or invalid in RIVALS_NEX_SECURE_URL.
func (n *nexConfig) status() (ok bool, missing string) {
	if n == nil || n.secureURL == "" {
		return false, "nex-secure-url"
	}
	if err := validateNexURL(n.secureURL); err != nil {
		return false, "invalid-nex-secure-url"
	}
	return true, ""
}

func validateNexURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "prudp", "prudps":
	default:
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("missing host")
	}
	return nil
}

// probeUpstream checks RIVALS_NEX_HEALTH_URL when configured.
func (n *nexConfig) probeUpstream(ctx context.Context) (probed bool, healthy bool) {
	if n == nil || n.healthURL == "" {
		return false, false
	}
	client := n.httpClient
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.healthURL, nil)
	if err != nil {
		return true, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return true, false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return true, resp.StatusCode >= 200 && resp.StatusCode < 300
}

type nexStatusResponse struct {
	Status              string   `json:"status"`
	Secure              string   `json:"secure"`
	TitleID             string   `json:"title_id"`
	GameServerID        string   `json:"game_server_id"`
	AuthHost            string   `json:"auth_host"`
	NEXVersion          string   `json:"nex_version"`
	StationScheme       string   `json:"station_scheme"`
	Protocols           []string `json:"protocols"`
	AccessKeyConfigured bool     `json:"access_key_configured"`
	UpstreamHealthy     *bool    `json:"upstream_healthy,omitempty"`
}

// nexStatus reports the switch-nex upstream configuration and verified NEX
// profile metadata. Returns 501 until RIVALS_NEX_SECURE_URL is configured.
func (s *server) nexStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	if ok, missing := s.nex.status(); !ok {
		log.Printf("[rivals] nex/status -> 501 (%s)", missing)
		writeStub(w, missing)
		return
	}
	resp := nexStatusResponse{
		Status:              "ok",
		Secure:              s.nex.secureURL,
		TitleID:             nexTitleID,
		GameServerID:        nexGameServerHex,
		AuthHost:            nexAuthHost,
		NEXVersion:          nexVersion,
		StationScheme:       nexStationScheme,
		Protocols:           append([]string(nil), nexActiveProtocols...),
		AccessKeyConfigured: s.nex.accessKeyConfigured,
	}
	if probed, healthy := s.nex.probeUpstream(r.Context()); probed {
		resp.UpstreamHealthy = &healthy
		if !healthy {
			resp.Status = "degraded"
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
