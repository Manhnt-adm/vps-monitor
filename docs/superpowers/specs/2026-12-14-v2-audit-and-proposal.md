# Personal VPS Monitor — v0.1.0 Independent Audit & v2.0 Proposal

- **Date:** 2026-12-14
- **Auditor:** Independent Swarm Worker (`gemini-4-neon-high`)
- **Target:** Personal VPS Monitor (`Manhnt-adm/vps-monitor` `v0.1.0`)

---

## 1. Independent Audit Findings on `v0.1.0`

### A. Security & Hardening Gaps (P0)
1. **CSRF / Origin Middleware (`internal/api/router.go:77-95`, `handlers_ws.go:28-34`):**
   - Mutating `POST/PATCH/DELETE` requests with a stripped/empty `Origin` header bypass `originCheckMiddleware` (no `Sec-Fetch-Site` check).
   - `originMatchesHost` ignores `u.Scheme` (allows `http://` origin when `!InsecureDev`).
2. **Non-Revocable Sessions & Password Management (`internal/auth/auth.go:138-170`, `handlers_auth.go:65-77`, `handlers_ws.go:106-132`):**
   - Logout clears the browser cookie only; stolen cookies remain valid for 7 days and open `/api/ui/ws` connections are not disconnected.
   - No password change endpoint/CLI; first-boot auto-generated password is logged in plaintext to `journald`.
3. **Rate-Limiter DoS & Proxy Trust (`internal/auth/ratelimit.go:56-104`, `handlers_ws.go:44-56`):**
   - `LoginLimiter` map can grow unbounded under distributed IP spray within the 15m window.
   - `/api/agent/ws` has no rate limiter for invalid Bearer tokens (floods hit SQLite on every request); `bcrypt` cost 12 has no concurrency guard on 1-core VPS.
   - `ExtractClientIP` falls back to spoofable first `X-Forwarded-For` IP when `CF-Connecting-IP` is absent.
4. **Supply Chain & Install Script Bugs (`scripts/install-*.sh`, `.github/workflows/release.yml`, `web/src/utils/format.ts`):**
   - `install-master.sh` and `install-agent.sh` do not verify SHA-256 `checksums.txt` published by `release.yml`.
   - `systemctl enable --now` does not restart an already-running service on upgrade.
   - Termux `install-agent.sh:79` uses `pkill -f "vps-agent"` (can self-kill `start-vps-agent.sh`), overwrites running binary in-place (`ETXTBSY`), and sources unquoted env values.
   - `release.yml` does not inject `-X main.version=${{ github.ref_name }}` (agent reports `"dev"`), and `go.mod` (`1.27.4`) mismatches CI (`1.23`).
   - Agent `runner.go` retries HTTP `401` every 30s forever after token rotation instead of backing off slowly.

### B. Reliability & 1C/1GB RAM VPS Risks (P0)
1. **Synchronous UI Broadcast Blocks Agents (`internal/hub/hub.go:72-77, 398-421`):**
   - `broadcast()` writes synchronously to all UI sockets with a 5s deadline; 1 slow UI client stalls agent read loops and causes false-offline flaps.
   - Missing Ping/Pong keepalives on both UI WS and Agent WS (zombie sockets behind Cloudflare Tunnel).
2. **Termux & Linux Collector Bugs (`internal/collector/linux.go`, `linux_parse.go`):**
   - **Critical (Termux):** Android 8+ returns `EACCES` on `/proc/stat` and `/proc/net/dev`, causing `Sample()` to error out in an infinite reconnect loop.
   - **Critical (Termux Disk):** `syscall.Statfs("/")` reads Android's read-only rootfs (~95–100% full) instead of `/data` or `$PREFIX`.
   - **Double-Counted Traffic:** Only `lo` is excluded; `docker0`, `veth*`, `br-*`, `tailscale0`, `wg*` double-count network traffic.
   - First sample after reconnect emits `0% CPU` / `0 B/s` and persists that zero-dip into SQLite.
3. **SQLite 1C/1GB Tuning & Clock Skew (`internal/store/store.go`, `hub.go:190-199`, `main.go:106-123`):**
   - Missing `PRAGMA cache_size=-4000`, `journal_size_limit=67108864`, `auto_vacuum=INCREMENTAL`, `wal_checkpoint(TRUNCATE)` after prune, and boot-time pruning.
   - `InsertSample` stores agent clock `msg.TS` instead of Master clock (agent clock skew hides metrics from history charts).
   - `offlineTimeout` is `15s` in `main.go` vs `10s` in spec.
4. **UI Sync Bugs (`web/src/api/client.ts:257`, `handlers_nodes.go`, `NodeTable.tsx:229`):**
   - Expired session WS handshake returns HTTP `401` -> browser receives code `1006`, trapping UI in `reconnecting` instead of redirecting to Login.
   - Node CRUD does not broadcast WS updates to other open tabs; relative timestamps (`last_seen_at`) do not tick when idle.

---

## 2. Proposed v2.0 & v2.1 Roadmap (Before Writing `/plan`)

### Release `v2.0` — Hardening + Vietnamese Card Grid UI + Alerts & Billing
1. **Track P0 — Security & 1C/1GB Stability Hardening:**
   - Non-blocking per-client WS write queues + server↔client & server↔agent Ping/Pong keepalives (also measuring live **WS RTT `latency_ms`**!).
   - Termux-safe Linux collector (graceful `EACCES` fallback, `$PREFIX`/`/data` disk auto-detect + `--disk-path`, virtual NIC filtering, initial delta priming).
   - Session revocation epoch (instant logout + UI WS disconnect + password change API), bounded `LoginLimiter` + `/api/agent/ws` invalid-token limiter + bcrypt concurrency guard, strict `Sec-Fetch-Site`/`Origin` + scheme check, Cloudflare-only proxy mode.
   - SQLite 1GB tuning (`cache_size`, `journal_size_limit`, incremental vacuum, WAL checkpoint, boot prune, Master-stamped `ts`, 10s `offlineTimeout`).
   - Hardened `install-master.sh` / `install-agent.sh` (mandatory SHA-256 `checksums.txt`, `systemctl restart`, Termux PID-file + atomic `mv` + safe env), `release.yml` version injection.
2. **Track P1-A — Vietnamese Card Grid UI (matching reference mockup):**
   - Full Vietnamese UI (`lang="vi"`), **Light / Dark theme toggle** (clean Light theme matching the uploaded screenshot + Technical Dark theme), **Card Grid / Table switcher**, search/filter/sort.
   - Top summary bar: `X/Y máy đang chạy · Tổng N nhân · M GB RAM · K cảnh báo` + Refresh + `+ Thêm máy` + `Cài đặt` + `Đăng xuất`.
   - 3-column responsive VPS cards: per-node accent color bar, status dot + Name + `Đang chạy · 150 ms` / `Đang xem` / `Ngoại tuyến` badge, CPU/RAM/Disk progress bars with exact specs, 3 mini-stat cells (`Tải 1/5/15p`, `Đã chạy`, `Swap`), alert status line (`Không có cảnh báo.` or active alerts), and `Mở máy này →` button opening the detail drawer (`1h`/`24h`/`7d` charts + config).
3. **Track P1-B — Alert Engine (Telegram) & VPS Renewal/Billing:**
   - Configurable alert thresholds (Offline, CPU/RAM/Disk/Swap sustained duration, expiring VPS) with cooldown + recovery notifications and in-app alert event log.
   - Telegram Bot settings (`bot_token`, `chat_id`, enabled toggle, `Gửi tin nhắn thử` button).
   - VPS billing/renewal metadata (`provider`, `price`, `currency`, `billing_cycle`, `expires_at`, `notes`, `accent_color`) with renewal countdown badge on cards and monthly spend summary.

### Release `v2.1` — Advanced Full Ops (P2, after v2.0 is battle-tested)
1. **TCPing / Multi-Target Network Quality Probes:** Agent-side outbound TCP latency & packet-loss probes to configurable targets + latency history chart in Drawer.
2. **Safe Opt-In Remote Ops / WebSSH:** Disabled by default (`--enable-ops` per agent), requires **TOTP 2FA** on Master + single-use WS ticket + PTY idle timeout + full session audit log.
