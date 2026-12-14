# Personal VPS Monitor (v1 MVP) — Architecture & Design Spec

- **Date:** 2026-12-14
- **Workspace:** `e:\Workspace\VPS-mornitor`
- **Status:** Draft for Review
- **Target Hardware:**
  - **Master Server:** 1 Core / 1 GB RAM Linux VPS (behind Cloudflare Tunnel or Reverse Proxy)
  - **Monitored Nodes (Agents):** Linux VPS (`amd64`/`arm64`, including 1C/1GB nodes) and Android Termux (`arm64`)

---

## 1. Purpose, Constraints & Success Criteria

### Purpose
Build a lightweight, self-hosted, personal VPS monitoring panel inspired by DStatus with no node count limits, clean architecture, and strong defense-in-depth security suitable for exposing behind a personal Cloudflare-managed domain.

### Non-Negotiable Constraints
1. **Low Resource Footprint:**
   - Master server idle memory target: **≤ 35 MB RAM** (running on 1C/1GB VPS without Node.js or Docker).
   - Agent idle memory target: **≤ 15 MB RAM** (single static Go binary, `CGO_ENABLED=0`, zero runtime dependencies on target VPS).
2. **Defense-in-Depth Security (Personal Cloudflare Domain):**
   - Zero SSH private keys stored on Master.
   - Agent v1 is strictly **read-only telemetry** (cannot execute commands from Master).
   - Master binds to `127.0.0.1:8080` by default (never accidentally exposed raw HTTP to `0.0.0.0`).
   - Recommended ingress: **Cloudflare Tunnel (`cloudflared`)** so no public ports (80/443) need to be opened on the Master VPS firewall.
3. **v1 MVP Scope Discipline (YAGNI):**
   - **In Scope (v1):** Real-time metrics (CPU, RAM, Swap, Disk, Load, Net In/Out, Uptime, Online/Offline), historical charts (`1h` / `24h` / `7d`), Admin Login + Rate Limiting, Node CRUD + one-time Agent Token issuance/rotation, Embedded React/Vite Dark UI, `install-master.sh`, `install-agent.sh`, GitHub Actions CI/Release for `linux/amd64` & `linux/arm64`.
   - **Explicitly Deferred to v2 (Full Ops):** Telegram/Webhook alerts, VPS renewal/billing tracker, TCPing/MTR latency probes, WebSSH/SFTP.

### Success Criteria
- A single `vps-master` binary serves both the REST/WebSocket API and the embedded React dashboard.
- A single `vps-agent` binary connects outbound to Master over `wss://` (or `ws://` in local dev), authenticates with a per-node token, and streams real metrics every 2 seconds.
- Disconnecting an agent marks the node `offline` within 10 seconds; reconnecting restores `online` automatically with exponential backoff.
- All Go unit/integration tests and Frontend TypeScript/Vite builds pass cleanly on `pc-workstation`.

---

## 2. System Architecture

```text
+--------------------+         Outbound WSS (TLS via Cloudflare)          +-----------------------------+
|  VPS / Termux Node | -------------------------------------------------> |      Cloudflare Edge        |
|  [vps-agent (Go)]  |   Authorization: Bearer <node_token>               |  (WAF / DDoS / TLS / Access)|
|  ~10MB RAM, no CGO |   JSON metrics every 2s (read-only /proc)          +--------------+--------------+
+--------------------+                                                                   |
                                                                          Cloudflare Tunnel (cloudflared)
                                                                          or Caddy (Origin Cert + UFW)
                                                                                         |
                                                                                         v (127.0.0.1:8080)
                                                                          +-----------------------------+
                                                                          |     vps-master (Go binary)  |
                                                                          |  - Embedded React/Vite UI   |
                                                                          |  - REST API + Auth/RateLim  |
                                                                          |  - WS Hub (Agent + UI)      |
                                                                          |  - SQLite (modernc, WAL)    |
                                                                          +-----------------------------+
```

### Repository Layout
```text
VPS-mornitor/
├── cmd/
│   ├── master/
│   │   ├── main.go              # CLI flags / env config, HTTP server, graceful shutdown
│   │   └── embed.go             # //go:embed dist/* serving SPA with fallback to index.html
│   └── agent/
│       └── main.go              # CLI flags / env config, collector loop, WS push + backoff
├── internal/
│   ├── protocol/
│   │   └── types.go             # Shared structs: MetricsPayload, HostInfo, NodeView, WS frames
│   ├── collector/
│   │   ├── collector.go         # Collector interface & platform dispatcher
│   │   ├── linux.go             # Pure-Go /proc/stat, /proc/meminfo, /proc/loadavg, /proc/net/dev, /proc/uptime, syscall.Statfs
│   │   ├── linux_parse.go       # Pure parsing functions (testable on Windows & Linux via fixtures)
│   │   └── stub_nonlinux.go     # Non-Linux dev/test fallback collector (Windows/macOS local demo)
│   ├── store/
│   │   ├── store.go             # SQLite init (modernc.org/sqlite), WAL pragmas, migrations
│   │   ├── nodes.go             # Node CRUD, token hash lookup, token rotation
│   │   ├── metrics.go           # Insert sample, downsampled bucket query (1h/24h/7d), 7-day retention cleanup
│   │   └── auth.go              # Admin credentials & session secret persistence
│   ├── auth/
│   │   ├── auth.go              # bcrypt (cost 12), secure random token/cookie signing (HMAC-SHA256)
│   │   └── ratelimit.go         # Per-IP login rate limiter (5 failed attempts / 15 min)
│   ├── hub/
│   │   └── hub.go               # In-memory live state, agent WS lifecycle, 10s offline detector, UI WS fan-out
│   └── api/
│       ├── router.go            # HTTP routes, security headers middleware, CORS/Origin checks
│       ├── handlers_auth.go     # POST /api/auth/login, POST /api/auth/logout, GET /api/auth/me
│       ├── handlers_nodes.go    # GET/POST /api/nodes, PATCH/DELETE /api/nodes/{id}, POST /api/nodes/{id}/rotate-token
│       ├── handlers_metrics.go  # GET /api/nodes/{id}/metrics?range=1h|24h|7d
│       └── handlers_ws.go       # GET /api/agent/ws (Bearer token), GET /api/ui/ws (Session cookie + Origin check)
├── web/                         # React 19 + TypeScript + Vite + Tailwind CSS
│   ├── src/
│   │   ├── api/                 # Typed REST + WebSocket client
│   │   ├── components/          # LoginView, NodeTable, NodeDetailDrawer, MetricChart, AddNodeModal
│   │   └── App.tsx
│   └── package.json
├── scripts/
│   ├── install-master.sh        # Installs vps-master + hardened systemd unit + Cloudflare Tunnel guide
│   └── install-agent.sh         # Detects arch/Termux, downloads vps-agent, sets up non-root systemd/termux boot
├── .github/workflows/
│   └── release.yml              # Runs Go + Web tests, builds web/dist, cross-compiles linux/amd64 & linux/arm64 binaries
├── go.mod
└── go.sum
```

---

## 3. Data Contracts & Protocol

### 3.1 Agent → Master WebSocket Protocol (`GET /api/agent/ws`)
- **Authentication:** HTTP header `Authorization: Bearer <64-char-hex-token>`. Master hashes the bearer token with SHA-256 and looks up the node in SQLite (`crypto/subtle` constant-time verification). Invalid tokens receive `401 Unauthorized` before upgrading to WebSocket.
- **Read Limit:** Master enforces `16 KB` max frame size and `15s` read deadline (refreshed on each message/pong).
- **Message Format (JSON):**
  ```json
  {
    "type": "metrics",
    "ts": 1765704000,
    "host": {
      "os": "linux",
      "arch": "amd64",
      "hostname": "vps-oracle-2",
      "cpu_cores": 1,
      "mem_total_bytes": 1030792151,
      "swap_total_bytes": 1073741824,
      "disk_total_bytes": 48318382080,
      "agent_version": "0.1.0"
    },
    "metrics": {
      "cpu_percent": 14.2,
      "mem_used_bytes": 412000000,
      "swap_used_bytes": 12000000,
      "disk_used_bytes": 12800000000,
      "load_1": 0.18,
      "load_5": 0.22,
      "load_15": 0.19,
      "net_rx_bps": 45200,
      "net_tx_bps": 12800,
      "net_rx_total": 982341234,
      "net_tx_total": 412341234,
      "uptime_sec": 432100
    }
  }
  ```
- **Cadence:** Agent sends `host` + `metrics` immediately on connect, then `metrics` every `2s` (`host` included on first frame and every 60s thereafter to keep payload ~350 bytes).
- **Reconnect:** Exponential backoff `1s -> 2s -> 4s -> 8s -> 16s -> 30s` (capped at `30s`) with ±20% jitter.

### 3.2 Master → Dashboard WebSocket Protocol (`GET /api/ui/ws`)
- **Authentication:** Valid `HttpOnly` session cookie + `Origin` header check matching request `Host` (prevents CSWSH).
- **Broadcast:**
  - On connect: sends `{"type": "snapshot", "nodes": [...]}` containing all registered nodes, their latest live metrics, and `online` / `offline` status.
  - On update: sends `{"type": "node_update", "node": {...}}` whenever a node sends fresh metrics or transitions to `offline`.

### 3.3 REST API Endpoints
| Method | Path | Auth | Purpose |
| :--- | :--- | :--- | :--- |
| `POST` | `/api/auth/login` | Public (Rate-limited) | Verify admin password, set `HttpOnly` session cookie |
| `POST` | `/api/auth/logout` | Session | Clear session cookie |
| `GET` | `/api/auth/me` | Session | Return `200 {"authenticated": true}` or `401` |
| `GET` | `/api/nodes` | Session | List all nodes with latest cached metrics & online status |
| `POST` | `/api/nodes` | Session | Create node (`name`, `region`, `tags`); returns node + **one-time raw `agent_token`** |
| `PATCH` | `/api/nodes/{id}` | Session | Update `name`, `region`, `tags` |
| `DELETE` | `/api/nodes/{id}` | Session | Delete node, disconnect active agent WS, delete its metric history |
| `POST` | `/api/nodes/{id}/rotate-token` | Session | Generate new token, overwrite hash in DB, disconnect old agent, return new one-time token |
| `GET` | `/api/nodes/{id}/metrics?range=1h\|24h\|7d` | Session | Return downsampled historical metric points (max ~120 buckets) |
| `GET` | `/api/health` | Public | Minimal `200 {"status": "ok"}` (no sensitive info) |

---

## 4. Storage Schema & Retention (SQLite WAL)

Engine: `modernc.org/sqlite` (pure Go, zero CGO) with pragmas:
- `PRAGMA journal_mode = WAL;`
- `PRAGMA synchronous = NORMAL;`
- `PRAGMA busy_timeout = 5000;`
- `PRAGMA foreign_keys = ON;`

### Tables
1. **`settings`** (`key TEXT PRIMARY KEY, value TEXT NOT NULL`)
   - Stores `admin_password_hash` (bcrypt cost 12) and `session_secret` (32-byte random hex generated on first boot).
2. **`nodes`**
   - `id TEXT PRIMARY KEY` (UUIDv4 or 16-byte hex)
   - `name TEXT NOT NULL`
   - `region TEXT NOT NULL DEFAULT ''`
   - `tags TEXT NOT NULL DEFAULT ''` (comma-separated)
   - `token_hash TEXT NOT NULL UNIQUE` (SHA-256 hex of raw agent token)
   - `os TEXT NOT NULL DEFAULT ''`, `arch TEXT NOT NULL DEFAULT ''`, `hostname TEXT NOT NULL DEFAULT ''`
   - `cpu_cores INTEGER NOT NULL DEFAULT 0`
   - `mem_total_bytes INTEGER NOT NULL DEFAULT 0`
   - `swap_total_bytes INTEGER NOT NULL DEFAULT 0`
   - `disk_total_bytes INTEGER NOT NULL DEFAULT 0`
   - `agent_version TEXT NOT NULL DEFAULT ''`
   - `last_seen_at INTEGER NOT NULL DEFAULT 0` (Unix seconds)
   - `created_at INTEGER NOT NULL`
3. **`metric_samples`**
   - `node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE`
   - `ts INTEGER NOT NULL` (Unix seconds)
   - `cpu_percent REAL NOT NULL`
   - `mem_used_bytes INTEGER NOT NULL`
   - `swap_used_bytes INTEGER NOT NULL`
   - `disk_used_bytes INTEGER NOT NULL`
   - `load_1 REAL NOT NULL`
   - `net_rx_bps INTEGER NOT NULL`
   - `net_tx_bps INTEGER NOT NULL`
   - `PRIMARY KEY (node_id, ts)`

### Write Throttling & Retention
- **Persist interval:** Hub buffers live metrics in RAM for instant UI push (every 2s), but persists to SQLite at most **once every 10 seconds per node** (reduces SD/SSD IOPS on cheap VPS).
- **Retention cleanup:** Background goroutine runs every 1 hour and deletes rows where `ts < now - 7*86400`.
- **Downsampling in SQL (`GET /api/nodes/{id}/metrics`):**
  - `1h` (`3600s`): bucket size `30s` (~120 points)
  - `24h` (`86400s`): bucket size `720s` (12m, ~120 points)
  - `7d` (`604800s`): bucket size `5040s` (84m, ~120 points)
  - Uses `GROUP BY (ts / bucket_sec)` with `AVG(...)` and `MAX(cpu_percent)` so spikes remain visible while keeping response payloads small (<15 KB).

---

## 5. Defense-in-Depth Security Design (Cloudflare-Ready)

Designed specifically so a non-specialist operator can safely expose this panel on a personal Cloudflare domain:

1. **Zero Public Ports via Cloudflare Tunnel (Recommended Deployment):**
   - `vps-master` binds to `127.0.0.1:8080` by default (`--listen 127.0.0.1:8080`).
   - `cloudflared` connects outbound to Cloudflare Edge and proxies `https://monitor.yourdomain.com` → `http://127.0.0.1:8080`.
   - Origin VPS IP is never exposed; UFW blocks all inbound traffic except SSH (or Tailscale).
2. **Authentication & Brute-Force Protection:**
   - First boot reads `ADMIN_PASSWORD` env var (min 12 chars recommended); if absent, generates a 20-character cryptographically random password, prints it once to stdout, and stores only its `bcrypt` (cost 12) hash in SQLite.
   - `POST /api/auth/login` enforces per-IP rate limiting: **max 5 failed attempts per 15-minute window**, returning `429 Too Many Requests` with `Retry-After`.
   - When `TRUST_PROXY=true` (behind Cloudflare), client IP is extracted from `CF-Connecting-IP` (falling back to `X-Forwarded-For` / `RemoteAddr`).
   - Session cookie flags: `HttpOnly=true`, `SameSite=Strict`, `Secure=true` (when `COOKIE_SECURE=true`, default `true` in production / `false` only with explicit `--insecure-dev` flag for localhost HTTP testing).
3. **Token Hygiene:**
   - Agent tokens are 32 bytes from `crypto/rand` (256-bit entropy).
   - Only SHA-256 hashes are stored in SQLite; raw tokens are returned **once** on node creation or token rotation.
4. **HTTP & WebSocket Hardening:**
   - Security headers on every response: `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Content-Security-Policy: default-src 'self'; connect-src 'self' ws: wss:; style-src 'self' 'unsafe-inline'; img-src 'self' data:;`.
   - Strict `Origin` validation on `/api/ui/ws` and state-mutating endpoints.
   - Connection caps: max 50 concurrent UI WebSockets, max 200 concurrent Agent WebSockets, 16 KB WS read limit, HTTP server `ReadHeaderTimeout: 5s`, `IdleTimeout: 60s`.
5. **Least-Privilege Systemd Units (`scripts/install-master.sh`, `scripts/install-agent.sh`):**
   - Both binaries run under dedicated non-root system users (`vps-master`, `vps-agent`) with `NoNewPrivileges=true`, `ProtectSystem=strict`, `PrivateTmp=true`.
   - Agent v1 has **zero command-execution capability** — purely read-only telemetry.

---

## 6. Frontend UI/UX Specification (Anti-AI-Slop Standard)

- **Visual System:** Technical dark theme (`#08090a` canvas, `#121417` surface, `1px solid rgba(255,255,255,0.08)` hairlines, single electric-blue accent `#3b82f6`, semantic status colors `#10b981` Online, `#f59e0b` Warning ≥80%, `#ef4444` Offline/Critical ≥90%).
- **Typography:** Inter / system sans-serif for labels; monospace + `font-variant-numeric: tabular-nums` right-aligned for all metrics (CPU %, RAM GB, Disk %, Net KB/s, Load, Uptime). Zero italic headings, zero decorative gradients, zero card-in-card nesting.
- **Views (v1 MVP):**
  1. **Login Screen:** Clean centered password form with clear error/rate-limit feedback.
  2. **Fleet Overview (Main View):**
     - Compact top summary bar: Total Nodes, Online, Offline, Aggregate Bandwidth (In/Out), Connection status indicator, `+ Add Node` button, `Logout` button.
     - High-density flat table/list of nodes: Status dot, Name + Region/Tags, CPU bar + %, RAM used/total + %, Disk used/total + %, Net In/Out, Load (1m), Uptime.
  3. **Node Detail Drawer / Panel:**
     - Triggered by clicking any node row.
     - Time range selector (`1h` / `24h` / `7d`) with lightweight SVG/Canvas charts (CPU %, RAM %, Network In/Out).
     - Host specs (OS, Arch, Hostname, Cores, Agent Version).
     - Actions: Edit name/region/tags, Rotate Token (shows one-time install command), Delete Node.
  4. **Add Node Modal:**
     - Form (`Name`, `Region`, `Tags`) → submits to `POST /api/nodes` → displays one-time copyable `curl -fsSL ... | bash -s -- --master https://<host> --token <token>` command with a clear warning that the token will not be shown again.

---

## 7. Testing & Verification Strategy

1. **Go Unit Tests (`go test ./...`):**
   - `internal/collector`: Deterministic parsing tests for `/proc/stat`, `/proc/meminfo`, `/proc/loadavg`, `/proc/net/dev`, `/proc/uptime` using fixture strings (runs on both Windows & Linux).
   - `internal/store`: In-memory/temp-dir SQLite tests for migrations, Node CRUD, SHA-256 token lookup, token rotation, metric insertion, SQL downsampling buckets (`1h`/`24h`/`7d`), and 7-day retention pruning.
   - `internal/auth`: bcrypt verification, HMAC session cookie sign/verify/tamper/expiry, per-IP rate limiter (5 attempts lock, window reset, `CF-Connecting-IP` handling).
   - `internal/hub` & `internal/api`: End-to-end HTTP + WebSocket tests using `httptest.Server` verifying auth rejection, agent connect/disconnect, offline timeout transition, UI snapshot & live update broadcast, and security headers.
2. **Frontend Verification (`web/`):**
   - `npm run build` (`tsc -b && vite build`) producing clean static assets embedded into `cmd/master/dist`.
3. **End-to-End Local Smoke Test:**
   - Build both `vps-master.exe` and `vps-agent.exe` on `pc-workstation`, run Master with `--insecure-dev`, create a node via API, connect Agent, verify live metrics stream and historical query return real data.
