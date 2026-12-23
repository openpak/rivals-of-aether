package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

const (
	statsTokenHeader      = "X-ROA-STATS-TOKEN"
	maxTelemetryBodyBytes = 1 << 20 // 1 MiB safety cap
)

// flexScalar accepts either a JSON string or JSON number (GameMaker's
// json_encode serializes real numbers as JSON numbers and strings as strings).
type flexScalar string

func (f *flexScalar) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = flexScalar(s)
		return nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&num); err != nil {
		return fmt.Errorf("expected string or number: %w", err)
	}
	// Reject booleans/objects/arrays that slipped past simple prefix checks.
	if _, err := num.Float64(); err != nil {
		return fmt.Errorf("invalid numeric scalar: %w", err)
	}
	*f = flexScalar(num.String())
	return nil
}

// StartTelemetry represents the verified POST /api/games/start JSON payload
// sent by the client's pre-match telemetry helper. Player names are counted
// and discarded without persistence.
type StartTelemetry struct {
	Version     flexScalar
	ConnectType flexScalar
	PlayerCount int
}

// FinishTelemetry represents the verified POST /api/games/finish JSON payload
// sent by the client's post-match telemetry helper. Player names are discarded
// without persistence.
type FinishTelemetry struct {
	Version       flexScalar `json:"version"`
	ConnectType   flexScalar `json:"connect_type"`
	Player1Char   flexScalar `json:"player1_char"`
	Player2Char   flexScalar `json:"player2_char"`
	Stage         flexScalar `json:"stage"`
	MatchTime     flexScalar `json:"match_time"`
	Player1Elo    flexScalar `json:"player1_elo"`
	Player2Elo    flexScalar `json:"player2_elo"`
	Player1Icon   flexScalar `json:"player1_icon"`
	Player2Icon   flexScalar `json:"player2_icon"`
	WinningPlayer flexScalar `json:"winning_player"`
}

func parseStartTelemetry(body []byte) (StartTelemetry, error) {
	var raw map[string]json.RawMessage
	if err := decodeJSONObject(body, &raw); err != nil {
		return StartTelemetry{}, err
	}
	var out StartTelemetry
	if v, ok := raw["version"]; ok {
		if err := json.Unmarshal(v, &out.Version); err != nil {
			return StartTelemetry{}, fmt.Errorf("invalid version: %w", err)
		}
	}
	if v, ok := raw["connect_type"]; ok {
		if err := json.Unmarshal(v, &out.ConnectType); err != nil {
			return StartTelemetry{}, fmt.Errorf("invalid connect_type: %w", err)
		}
	}
	for k, v := range raw {
		if strings.HasPrefix(k, "player") && strings.HasSuffix(k, "_name") {
			var name flexScalar
			if err := json.Unmarshal(v, &name); err != nil {
				return StartTelemetry{}, fmt.Errorf("invalid %s: %w", k, err)
			}
			out.PlayerCount++
		}
	}
	return out, nil
}

func parseFinishTelemetry(body []byte) (FinishTelemetry, error) {
	var raw map[string]json.RawMessage
	if err := decodeJSONObject(body, &raw); err != nil {
		return FinishTelemetry{}, err
	}
	var out FinishTelemetry
	if err := json.Unmarshal(body, &out); err != nil {
		return FinishTelemetry{}, err
	}
	return out, nil
}

func decodeJSONObject(body []byte, dst *map[string]json.RawMessage) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return errors.New("empty body")
	}
	if trimmed[0] != '{' {
		return errors.New("expected JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if *dst == nil {
		return errors.New("expected non-null JSON object")
	}
	// Ensure no trailing non-whitespace tokens.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing data after JSON object")
	}
	return nil
}

var errBodyTooLarge = errors.New("request body too large")

func (s *server) readTelemetryRequest(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return nil, false
	}
	if s.statsToken != "" {
		got := r.Header.Get(statsTokenHeader)
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.statsToken)) != 1 {
			log.Printf("[rivals] telemetry %s rejected: invalid %s", r.URL.Path, statsTokenHeader)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return nil, false
		}
	}
	body, err := readBoundedBody(r.Body, maxTelemetryBodyBytes)
	if errors.Is(err, errBodyTooLarge) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body_too_large"})
		return nil, false
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "read_error"})
		return nil, false
	}
	return body, true
}

func readBoundedBody(rc io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errBodyTooLarge
	}
	return data, nil
}

// telemetryStart accepts POST /api/games/start match-start reports and keeps
// nothing: the client fires and forgets the request and never reads the body.
func (s *server) telemetryStart(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readTelemetryRequest(w, r)
	if !ok {
		return
	}
	parsed, err := parseStartTelemetry(body)
	if err != nil {
		log.Printf("[rivals] telemetry POST %s invalid body (%d bytes): %v", r.URL.Path, len(body), err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	log.Printf("[rivals] telemetry POST %s version=%q connect_type=%q players=%d token_present=%v",
		r.URL.Path, parsed.Version, parsed.ConnectType, parsed.PlayerCount, r.Header.Get(statsTokenHeader) != "")
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "{}\n")
}

// telemetryFinish accepts POST /api/games/finish match-finish reports and keeps
// nothing: the client fires and forgets the request and never reads the body.
func (s *server) telemetryFinish(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readTelemetryRequest(w, r)
	if !ok {
		return
	}
	parsed, err := parseFinishTelemetry(body)
	if err != nil {
		log.Printf("[rivals] telemetry POST %s invalid body (%d bytes): %v", r.URL.Path, len(body), err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	log.Printf("[rivals] telemetry POST %s version=%q connect_type=%q stage=%q time=%q winner=%q token_present=%v",
		r.URL.Path, parsed.Version, parsed.ConnectType, parsed.Stage, parsed.MatchTime, parsed.WinningPlayer,
		r.Header.Get(statsTokenHeader) != "")
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "{}\n")
}
