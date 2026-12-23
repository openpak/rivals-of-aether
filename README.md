# Rivals of Aether

OpenPak's Rivals of Aether Server.

| | |
| --- | --- |
| Game | Rivals of Aether |
| Network | Nintendo Switch |
| Title ID | `0100D2700DE7C000` |
| Licence | AGPL-3.0-only |

## What it serves

| Host | What | Served by |
| --- | --- | --- |
| `n.n.srv.nintendo.net`, `s.n.srv.nintendo.net` + secure PRUDP (`prudps`) | NEX 4.6.4 auth (`0x2A28FB00`), NAT traversal, matchmaking, Ranking2 leaderboards | [`switch-nex`](https://github.com/openpak/switch-nex) (see [docs/nex.md](docs/nex.md)) |
| `stats.rivalsofaether.com` | match start/finish JSON telemetry (`POST /api/games/start`, `POST /api/games/finish`, plain HTTP) | this repo (`rivals-of-aetherd`) |
| `www.rivalsofaether.com` | in-game news CDN (`GET /files/ingame_assets/news_data.txt`, `news0.png`–`news2.png`) | this repo (`rivals-of-aetherd`) |

## Run

```sh
GOWORK=off go run ./cmd/rivals-of-aetherd
```

| Variable | Default | Meaning |
| --- | --- | --- |
| `RIVALS_ADDR` | `:23570` | telemetry + news HTTP listen address (behind the TLS terminator) |
| `RIVALS_HEALTH_ADDR` | `:23571` | `/healthz` listen address |
| `RIVALS_NEX_SECURE_URL` | — | `switch-nex` secure upstream URL (e.g. `prudps://127.0.0.1:23161`) |
| `RIVALS_NEX_HEALTH_URL` | — | optional `switch-nex` HTTP health endpoint probed by `/v1/nex/status` |
| `RIVALS_NEX_ACCESS_KEY` / `RIVALS_NEX_ACCESS_KEY_FILE` | — | optional NEX access key loaded from env or file (never hardcoded or returned) |
| `RIVALS_STATS_TOKEN` / `RIVALS_STATS_TOKEN_FILE` | — | optional expected `X-ROA-STATS-TOKEN` value; empty accepts any header |
| `RIVALS_NEWS_DIR` | — | directory serving `news_data.txt` and `news0.png`–`news2.png`; empty answers `204` |
| `NX_INTERNAL_URL` | `http://127.0.0.1:20070` | `nx-baas` internal API |
| `NX_INTERNAL_KEY` | — | its `X-Internal-Key` (or `OPENPAK_INTERNAL_KEY`) |

## Docs

- [Protocol](docs/protocol.md)
- [NEX registry spec](docs/nex.md)
- [Ports](docs/ports.md)

## Licence

AGPL-3.0-only. See [LICENSE](LICENSE).
