# NEX registry spec — rivals-of-aether (for switch-nex)

Delivery spec for the `switch-nex` registry integration. This repo does NOT
edit `switch-nex`; the `switch-nex` owner copies updates from this spec into
`cmd/switch-nexd/main.go`.

## Client summary

| Field | Value |
| --- | --- |
| Title | Rivals of Aether (Dan Fornace, display version `2.0.0`, update `v655360`) |
| Title ID | `0100D2700DE7C000` |
| Engine | GameMaker Studio 2 YYC (`7.7.1.438`) |
| NEX version | `4.6.4`, modules `MM`, `R2`, `VS` (no Pia banner) |
| Game server ID | `0x2A28FB00` (`707328768`) |
| Access key | `REDACTED_KEY` (stored only in deployment secrets / `switch-nex` runtime config, never committed) |
| Auth hostname | `g2a28fb00-lp1.s.n.srv.nintendo.net` (formatted at runtime via `g%08x-%%.s.n.srv.nintendo.net` + `nn::nsd::ResolveEx`, wrapped as `https://%s/`) |
| Login timeout | `60000` ms (`0xea60`) |
| Secure transport | `prudps` (NEX core transport type `2`; client URL parser supports `prudp`, `prudps`, `udp`) |
| NNCS / NAT check | `nncs1-%.n.n.srv.nintendo.net`, `nncs2-%.n.n.srv.nintendo.net` on UDP `10025` (`0x2729`) and `10125` (`0x278D`) |
| Port base | **23160** (auth `23160`, secure `23161`, healthz `23162`) |

## Pairing provenance (direct same-call proof)

Static disassembly of the update `main` ELF (0-based module vaddrs) proves the
Game Server ID and Access Key are passed together in the same call:

1. `gml_Script_switch_attempt_nex_login` (`0x225f7e0`) loads the access key
   string (`0x417cd95` via pointer slot `0x491d770`, `REDACTED_KEY`) and the
   GameMaker `RValue` double `707328768.0` (`0x2A28FB00`, f64 bytes
   `000000807d14c541` at `0x417cde8` via pointer slot `0x491d778`), and calls
   `switch_gameserver_login_user(user_index, 0x2A28FB00, REDACTED_KEY)`
   (`0x491d780`).
2. `switch_gameserver_login_user` (`0x39bea50`) initializes the NEX core with
   transport type `2` (`prudps`) if uninitialized, then invokes
   `NgsFacade::Login` (`0x3a9b2f0` -> `0x3a9add0`) with `gameServerID = 0x2A28FB00`,
   `accessKey = REDACTED_KEY`, and `timeout = 0xea60` (60,000 ms).
3. `NgsFacade::Login` sets the access key via `0x3a9b330` and stores
   `gameServerID` at `JobLogin + 0x164`.
4. `JobLogin` execution (`0x3a9c3f0`) loads `gameServerID` at `0x3a9c5a8`,
   formats `g%08x-%%.s.n.srv.nintendo.net` (`0x3cee5cc`) via `snprintf` at
   `0x3a9c5c0`, resolves it through `nn::nsd::ResolveEx` at `0x3a9c5cc`, and
   constructs `https://%s/` (`0x3d4c67d`) at `0x3a9c5d4`.

Note: earlier recon notes recorded a decimal conversion typo (`706199552`,
which is `0x2A17B000`). The observed IEEE 754 f64 value at `0x417cde8` is
`707328768.0` = `0x2A28FB00`.

## Verified active NEX protocols and RPC methods

Every NEX client instantiated by the GameMaker Switch runtime (`0x39be000`–
`0x39c6000`) and every RPC method ID it serializes:

| Protocol | ID | Client class (RTTI) | Called methods | GML runtime wrapper |
| --- | --- | --- | --- | --- |
| `NATTraversal` | `0x03` (3) | `NATTraversalClient`, `NATTraversalRelayClient`, `RVNATRelay`, `RVNATEcho`, `RVConnectivityTester` | Started in `switch_matchmaking_start` (`0x39c27e0` -> `0x39d5480`), stopped in `switch_matchmaking_stop` (`0x39c2ab0`) | `switch_matchmaking_start`, `switch_matchmaking_stop` |
| `Matchmaking` | `0x15` (21) | base of `MatchmakeExtensionClient` (`0x39d1fd0`) | base session client | — |
| `MatchmakeProtocol2` | `0x32` (50) | member of `MatchmakeExtensionClient` (`0x39d1fd0`) | `0x01` (`EndParticipation` / leave session, `0x39d2960`) | `switch_matchmaking_session_leave` (`0x39c3040`) |
| `MatchmakeExtension` | `0x6D` (109) | `MatchmakeExtensionClient` (`0x39cd060`), DDL `MatchmakeSession` + `PersistentGathering` | `0x26` (`CreateMatchmakeSessionWithParam`, `0x39cd450`), `0x27` (`JoinMatchmakeSessionWithParam`, `0x39cd640`), `0x28` (`AutoMatchmakeWithSearchCriteria_Postpone`, `0x39cd260`), `0x34` (`BrowseMatchmakeSessionNoHolderNoResultRange`, `0x39cda20`) | `switch_matchmaking_session_create` (`0x39c2c00`), `switch_matchmaking_session_join` (`0x39c3510`), `switch_matchmaking_session_autojoin` (`0x39c3870`), `switch_matchmaking_session_find` (`0x39c31f0`) |
| `Ranking2` | `0x7A` (122) | `Ranking2Client` (`0x39ca7f0`) | `0x01` (`PutScore`, `0x39ca950`), `0x03` (`PutCommonData`, `0x39cabb0`), `0x05` (`GetRanking`, `0x39cadc0`) | `switch_leaderboard_post_score` (`0x39c01a0`), `switch_leaderboard_post_common_data` (`0x39c0300`), `switch_leaderboard_get_scores` (`0x39bff90`) |

### Protocols NOT used by the client

- **`MatchmakeReferee`**: not instantiated or called anywhere in the binary
  (`MatchmakeRefereeClient` is absent; only `MatchmakeReferee::*` error strings
  exist inside `nn::nex::qResult::GetErrorString` at `0x3a05790`).
- **`Ranking` (v1, protocol `0x70`)**: not instantiated or called
  (`RankingClient` is absent); all leaderboards use `Ranking2` (`0x7A`).

## Staged registry spec for `switch-nex`

Compared to the initial entry previously landed in `switch-nex`, static
verification requires two updates:

1. **Enable `Ranking2`** (`e.Ranking2 = true`) so `switch_leaderboard_post_score`
   (`0x7A/0x01`), `switch_leaderboard_post_common_data` (`0x7A/0x03`), and
   `switch_leaderboard_get_scores` (`0x7A/0x05`) succeed instead of returning
   `NotImplemented`.
2. **Drop `e.MatchmakeReferee = true`** (unused by the client) and correct the
   comment decimal from `706199552` to `707328768`.

```go
{"rivals-of-aether", 23160, "REDACTED_KEY", func(e *protocols.Env) {
    // Rivals of Aether (0100D2700DE7C000, game server 0x2A28FB00 = 707328768).
    // GameMaker Studio 2 YYC runner, NEX 4.6.4 (MM/R2/VS, no Pia).
    // Active clients: NATTraversal (0x03), Matchmaking/MatchmakeProtocol2 (0x15/0x32),
    // MatchmakeExtension (0x6D: 0x26/0x27/0x28/0x34), Ranking2 (0x7A: 0x01/0x03/0x05).
    // MatchmakeReferee and Ranking v1 are not instantiated or called.
    e.StationScheme = "prudps"
    e.Pia = protocols.LegacyPia()
    e.Match = protocols.NewMatchmakingStore()
    e.Ranking2 = true
    e.FinalizeCreateSession = true
    e.JoinEchoSession = true
    e.JoinRecapParticipate = true
}}
```

Remaining runtime validation: confirm live DNS/SNI (`g2a28fb00-lp1.s.n.srv.nintendo.net`),
matchmaking join/autojoin flow, NAT traversal hole-punch/relay, and Ranking2
leaderboard score/common-data round-trips on a routed Switch or Harbor boot,
plus base-v0 vs update-v655360 diff once base-v0 NCA keys are available.
