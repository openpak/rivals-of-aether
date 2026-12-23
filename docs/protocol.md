# Rivals of Aether wire protocol (Switch 0100D2700DE7C000)

Verified from static analysis of the Switch update (`v655360`, display version
`2.0.0`, GameMaker Studio 2 YYC runner `7.7.1.438`). Keep this file in step
with `cmd/rivals-of-aetherd`.

## Netplay: NEX 4.6.4 over secure PRUDP

- **SDK modules**: `NEX-4_6_4`, `NEX_MM-4_6_4`, `NEX_R2-4_6_4`, `NEX_VS-4_6_4`.
  No Pia banner; no Photon / PlayFab / EOS / Demonware / Unity / Unreal
  markers.
- **Game server ID & auth host**: `0x2A28FB00` (`707328768`), access key
  `REDACTED_KEY`, passed directly in the same call from
  `gml_Script_switch_attempt_nex_login` to `switch_gameserver_login_user` and
  `NgsFacade::Login` (timeout `60000` ms). `JobLogin` formats
  `g%08x-%%.s.n.srv.nintendo.net`, resolves it via `nn::nsd::ResolveEx` to
  `g2a28fb00-lp1.s.n.srv.nintendo.net`, and wraps it as `https://%s/`.
- **Transport**: `switch_gameserver_login_user` initializes NEX core with
  transport type `2` (`prudps`; URL parser accepts `prudp`, `prudps`, `udp`).
- **NAT / NNCS**: `NATTraversalClient` (protocol `0x03`) +
  `NATTraversalRelayClient`, `RVNATRelay`, `RVNATEcho`, and
  `RVConnectivityTester` are instantiated on `switch_matchmaking_start` and
  stopped on `switch_matchmaking_stop`. NNCS probes
  `nncs1-%.n.n.srv.nintendo.net` and `nncs2-%.n.n.srv.nintendo.net` on UDP
  ports `10025` (`0x2729`) and `10125` (`0x278D`).
- **Active NEX protocols & RPC methods**:
  - `NATTraversal` (`0x03`): NAT session / relay / connectivity tester.
  - `Matchmaking` (`0x15`) + `MatchmakeProtocol2` (`0x32`): method `0x01`
    (`EndParticipation` via `switch_matchmaking_session_leave`).
  - `MatchmakeExtension` (`0x6D`, DDL `MatchmakeSession` and
    `PersistentGathering`):
    - `0x26` (`CreateMatchmakeSessionWithParam`) via `switch_matchmaking_session_create`
    - `0x27` (`JoinMatchmakeSessionWithParam`) via `switch_matchmaking_session_join`
    - `0x28` (`AutoMatchmakeWithSearchCriteria_Postpone`) via `switch_matchmaking_session_autojoin`
    - `0x34` (`BrowseMatchmakeSessionNoHolderNoResultRange`) via `switch_matchmaking_session_find`
  - `Ranking2` (`0x7A`):
    - `0x01` (`PutScore`) via `switch_leaderboard_post_score`
    - `0x03` (`PutCommonData`) via `switch_leaderboard_post_common_data`
    - `0x05` (`GetRanking`) via `switch_leaderboard_get_scores`
- **Unused SDK protocols**: `MatchmakeReferee` (only error strings in
  `qResult::GetErrorString`) and `Ranking` v1 (`RankingClient`) are not
  instantiated or called by the game.

Netplay is served by `switch-nex`, not this repo: see [nex.md](nex.md) for the
complete staged registry spec.

## Telemetry: stats.rivalsofaether.com

First-party match telemetry over **plain HTTP** via GameMaker's `http_request`.
Both endpoints are fire-and-forget: neither script registers an HTTP async
callback (`Other_62`) to inspect the response body.

Common request headers sent on both endpoints:

| Header | Value |
| --- | --- |
| `Cache-Control` | `max-age=0` |
| `X-ROA-STATS-TOKEN` | static client token (redacted; optionally enforced via `RIVALS_STATS_TOKEN`) |
| `Content-Type` | `application/json` |

### `POST /api/games/start`

Sent by `gml_Script_pre_match_post` before a match starts.

JSON object fields:

- `version` (string or number)
- `connect_type` (string or number)
- `player<N>_name` (for each participating player slot, e.g. `player1_name`, `player2_name`)

`rivals-of-aetherd` validates the `POST` method and JSON object structure,
discards player names without persistence, and replies `200 OK` with `{}`.

### `POST /api/games/finish`

Sent by `gml_Script_post_match_post` when a match ends.

JSON object fields:

- `version`, `connect_type`
- `player1_name`, `player2_name`
- `player1_char`, `player2_char`
- `stage`, `match_time`
- `player1_elo`, `player2_elo`
- `player1_icon`, `player2_icon`
- `winning_player` (`1` or `2`)

`rivals-of-aetherd` validates the `POST` method and JSON object structure,
discards player names without persistence, and replies `200 OK` with `{}`.

## News CDN: www.rivalsofaether.com

In-game main-menu news feed over **HTTPS**, handled by
`gml_Object_mainMenu_obj_Step_0` (`http_get`) and
`gml_Object_mainMenu_obj_Other_62` (`Async - HTTP` + `sprite_add`).

| Request | Wire format & behavior | `rivals-of-aetherd` answers |
| --- | --- | --- |
| `GET /files/ingame_assets/news_data.txt?=<cachebuster>` | Client checks `http_status == 200` and parses `\n`-delimited plain text (see below). Non-200 clears news cleanly. | Staged file (`text/plain; charset=utf-8`), else `204 No Content` |
| `GET /files/ingame_assets/news0.png?=<version>` | Banner sprite for news slot 0 (`sprite_add`) | Staged PNG (`image/png`), else `204 No Content` |
| `GET /files/ingame_assets/news1.png?=<version>` | Banner sprite for news slot 1 (`sprite_add`) | Staged PNG (`image/png`), else `204 No Content` |
| `GET /files/ingame_assets/news2.png?=<version>` | Banner sprite for news slot 2 (`sprite_add`) | Staged PNG (`image/png`), else `204 No Content` |

### `news_data.txt` format

Plain text (`\n`-delimited, 4 lines):

```text
<numeric_version>
<slot_0_url_or_empty>
<slot_1_url_or_empty>
<slot_2_url_or_empty>
```

1. **Line 1**: version revision string; the client extracts digits with
   `string_digits` and skips reloading banners if the version has not changed.
2. **Lines 2–4** (slots `0`, `1`, `2`): optional click-through URL for each
   banner. The client keeps a line only when its first 4 characters match
   `http` or `www.`, clearing all other lines to empty.
3. For each slot `i` in `0..2`, the client loads
   `https://www.rivalsofaether.com/files/ingame_assets/news<i>.png?=<version>`
   via `sprite_add`.

## Complete HTTP endpoint audit (what is not here)

Auditing every `http_request`, `http_get`, `http_get_file`, `http_post_string`,
`sprite_add`, and `Other_62` (`Async - HTTP`) caller in the binary confirms
there are no other game HTTP or matchmaking endpoints:

- **Sentry crash reporting** (`gml_Script_sentry_capture_message`,
  `gml_Object_sentry_handler_Other_62`) dials `sentry.io`; OpenPak does not
  answer it.
- **GMLive dev live-reloader** (`gml_Object_obj_gmlive_Create_0`,
  `gml_Script_live_update`, `gml_Object_obj_gmlive_Other_62`) references
  `http://localhost:5100` (inactive development utility).
- `smash.gg`, `store.steampowered.com`, `symbiotestudios.com`,
  `buddy4thekids.com`, and `rivalsofaether.com/ceo` are external `url_open`
  store/promo links, not game APIs.
- Matchmaking, lobbies, NAT traversal, and leaderboards are all NEX 4.6.4
  (see [nex.md](nex.md)), not REST.
