# Personal VPS Monitor (v1 MVP) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `subagent-driven-development` (or `/swarm` workers) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a lightweight, self-hosted, personal VPS monitoring system (v1 MVP) consisting of a single-binary Go Master server (with embedded React/Vite dark UI and pure-Go SQLite) and a single-binary Go Agent designed to run safely on 1 Core / 1 GB RAM VPS nodes behind a Cloudflare domain.

**Architecture:** `vps-agent` collects `/proc` and `statfs` telemetry in pure Go (`CGO_ENABLED=0`) and pushes JSON frames outbound over WebSocket (`wss://`) every 2 seconds using a per-node Bearer token. `vps-master` binds `127.0.0.1:8080` by default (behind Cloudflare Tunnel), validates SHA-256 hashed tokens, broadcasts live updates to authenticated dashboard clients over WebSocket, throttles SQLite WAL writes to 10s/node with 7-day retention, and serves the embedded React/Vite SPA.

**Tech Stack:** Go (`1.23+`, `CGO_ENABLED=0`), `modernc.org/sqlite`, `github.com/gorilla/websocket`, `golang.org/x/crypto/bcrypt`, React + TypeScript + Vite + Tailwind CSS v3/v4, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-12-14-vps-monitor-mvp-design.md`

---

## Global Constraints

- Pure Go (`CGO_ENABLED=0`) for both `cmd/master` and `cmd/agent` so `linux/amd64` and `linux/arm64` cross-compile cleanly with zero CGO dependencies.
- Master binds `127.0.0.1:8080` by default (`--listen 127.0.0.1:8080`).
- Agent v1 is strictly read-only telemetry: zero remote command execution endpoints or shell exec calls.
- Agent tokens are 32-byte `crypto/rand` hex (64 chars); only SHA-256 hashes are stored in SQLite; raw tokens are returned once on creation or rotation.
- Admin password stored as `bcrypt` (cost 12); login rate-limited to max 5 failed attempts per 15-minute window per IP (`CF-Connecting-IP` honored only when `TRUST_PROXY=true`).
- Session cookies: `HttpOnly=true`, `SameSite=Strict`, `Secure=true` (disabled only when `--insecure-dev` is explicitly passed).
- WebSocket caps: `16 KB` max read limit, `15s` read deadline, max 50 UI WS connections, max 200 Agent WS connections, strict `Origin` check on `/api/ui/ws`.
- SQLite pragmas: `WAL`, `synchronous=NORMAL`, `busy_timeout=5000`, `foreign_keys=ON`; persist at most once per `10s` per node; prune samples older than `7 days` (`7*86400s`).
- UI follows Anti-AI-Slop dark theme: `#08090a` canvas, `#121417` surface, `1px solid rgba(255,255,255,0.08)` borders, `#3b82f6` single accent, `#10b981`/`#f59e0b`/`#ef4444` status colors, right-aligned monospace `tabular-nums`, zero italic headings, zero decorative gradients.

## Review Focus

1. **Spoofed `CF-Connecting-IP` bypass:** When `TRUST_PROXY=false` (default), `ExtractClientIP` MUST ignore `CF-Connecting-IP` and `X-Forwarded-For` and use `RemoteAddr` only (pinned in Task 3).
2. **Negative network throughput on counter reset/wrap:** When `/proc/net/dev` counters reset (e.g., interface restart), `ComputeNetRates` MUST clamp delta to `0` rather than returning negative bytes/sec (pinned in Task 4).
3. **Cross-Site WebSocket Hijacking (CSWSH):** `/api/ui/ws` MUST reject upgrade requests whose `Origin` host does not match `r.Host` with `403 Forbidden` (pinned in Task 5).
4. **Revoked/rotated agent token staying connected:** `POST /api/nodes/{id}/rotate-token` and `DELETE /api/nodes/{id}` MUST immediately close any active WebSocket for that node (pinned in Task 5).
5. **Oversized WebSocket payload DoS:** Sending a >16 KB frame to `/api/agent/ws` MUST terminate the connection without crashing or OOMing Master (pinned in Task 5).

---

### Task 1: Project Scaffolding & Shared Protocol

**Files:**
- Create: `go.mod`
- Create: `.gitignore`
- Create: `internal/protocol/types.go`
- Test: `internal/protocol/types_test.go`

**Interfaces:**
- Consumes: None
- Produces:
  - `type HostInfo struct` (JSON tags: `os`, `arch`, `hostname`, `cpu_cores`, `mem_total_bytes`, `swap_total_bytes`, `disk_total_bytes`, `agent_version`)
  - `type Metrics struct` (JSON tags: `cpu_percent`, `mem_used_bytes`, `swap_used_bytes`, `disk_used_bytes`, `load_1`, `load_5`, `load_15`, `net_rx_bps`, `net_tx_bps`, `net_rx_total`, `net_tx_total`, `uptime_sec`)
  - `type AgentMessage struct` (JSON tags: `type`, `ts`, `host` omitempty, `metrics` omitempty)
  - `type NodeView struct` (JSON tags: `id`, `name`, `region`, `tags`, `online`, `last_seen_at`, `host`, `metrics`)
  - `type MetricPoint struct` (JSON tags: `ts`, `cpu_percent`, `cpu_max`, `mem_used_bytes`, `swap_used_bytes`, `disk_used_bytes`, `load_1`, `net_rx_bps`, `net_tx_bps`)
  - `type UIMessage struct` (JSON tags: `type`, `nodes` omitempty, `node` omitempty)
  - `func (m *AgentMessage) Validate() error`

- [ ] **Step 1: Initialize Go module and `.gitignore`**
  - Run `go mod init github.com/martin/vps-monitor` and add dependencies: `modernc.org/sqlite`, `github.com/gorilla/websocket`, `golang.org/x/crypto`.
  - Create `.gitignore` ignoring binaries (`*.exe`, `vps-master`, `vps-agent`), `*.db*`, `web/node_modules/`, `cmd/master/dist/*` (except `.gitkeep`).
- [ ] **Step 2: Write failing protocol tests in `internal/protocol/types_test.go`**
  - `TestAgentMessage_JSONRoundTrip`: marshal/unmarshal full `AgentMessage` and verify every JSON field name matches Spec Section 3.1.
  - `TestAgentMessage_Validate`: rejects `type != "metrics"`, `ts <= 0`, `metrics == nil`, `cpu_percent < 0 || cpu_percent > 100`, negative byte counts; accepts valid payload.
- [ ] **Step 3: Run test to verify it fails**
  - Run: `go test ./internal/protocol -v`
  - Expected: FAIL (package/types not defined).
- [ ] **Step 4: Implement `internal/protocol/types.go`**
  - Define all structs and `Validate() error`.
- [ ] **Step 5: Run test to verify it passes**
  - Run: `go test ./internal/protocol -v`
  - Expected: PASS.
- [ ] **Step 6: Commit**
  - `git add go.mod go.sum .gitignore internal/protocol/`
  - `git commit -m "feat: scaffold Go module and shared protocol types"`

---

### Task 2: SQLite Store, Migrations & Retention

**Files:**
- Create: `internal/store/store.go`
- Create: `internal/store/auth.go`
- Create: `internal/store/nodes.go`
- Create: `internal/store/metrics.go`
- Test: `internal/store/store_test.go`

**Interfaces:**
- Consumes: `internal/protocol` (`HostInfo`, `Metrics`, `MetricPoint`)
- Produces:
  - `type NodeRecord struct` (`ID`, `Name`, `Region`, `Tags`, `TokenHash`, `Host protocol.HostInfo`, `LastSeenAt int64`, `CreatedAt int64`)
  - `type Store struct`
  - `func Open(dbPath string) (*Store, error)` and `func (s *Store) Close() error`
  - `func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)`
  - `func (s *Store) SetSetting(ctx context.Context, key, value string) error`
  - `func (s *Store) CreateNode(ctx context.Context, id, name, region, tags, tokenHash string, now int64) (NodeRecord, error)`
  - `func (s *Store) ListNodes(ctx context.Context) ([]NodeRecord, error)`
  - `func (s *Store) GetNode(ctx context.Context, id string) (NodeRecord, error)` (`ErrNotFound` when missing)
  - `func (s *Store) GetNodeByTokenHash(ctx context.Context, tokenHash string) (NodeRecord, error)`
  - `func (s *Store) UpdateNode(ctx context.Context, id, name, region, tags string) (NodeRecord, error)`
  - `func (s *Store) RotateNodeToken(ctx context.Context, id, newTokenHash string) error`
  - `func (s *Store) DeleteNode(ctx context.Context, id string) error`
  - `func (s *Store) UpdateNodeHostAndSeen(ctx context.Context, id string, host *protocol.HostInfo, lastSeen int64) error`
  - `func (s *Store) InsertSample(ctx context.Context, nodeID string, ts int64, m protocol.Metrics) error`
  - `func (s *Store) QueryMetrics(ctx context.Context, nodeID, rangeStr string, now int64) ([]protocol.MetricPoint, error)` (accepts `"1h"`, `"24h"`, `"7d"`; returns `ErrInvalidRange` otherwise)
  - `func (s *Store) PruneMetricsOlderThan(ctx context.Context, cutoffUnix int64) (int64, error)`

- [ ] **Step 1: Write failing store tests in `internal/store/store_test.go`**
  - `TestStore_SettingsRoundTrip`
  - `TestStore_NodeCRUDAndTokenRotation` (create, lookup by token hash, update metadata, rotate token invalidates old hash and matches new hash, delete cascades `metric_samples`)
  - `TestStore_MetricsDownsamplingAndRetention` (insert samples across 8 days; verify `QueryMetrics` buckets for `1h`=`30s`, `24h`=`720s`, `7d`=`5040s` compute `AVG` + `MAX(cpu_percent)` and reject `"30d"` with `ErrInvalidRange`; verify `PruneMetricsOlderThan` deletes >7-day rows only).
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test ./internal/store -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `store.go`, `auth.go`, `nodes.go`, `metrics.go`**
  - Use `modernc.org/sqlite` driver `"sqlite"`, apply WAL, `synchronous=NORMAL`, `busy_timeout=5000`, `foreign_keys=ON`, `SetMaxOpenConns(1)` to avoid SQLite write lock contention on 1C VPS.
  - Create schema tables `settings`, `nodes`, `metric_samples` matching Spec Section 4.
- [ ] **Step 4: Run test to verify it passes**
  - Run: `go test ./internal/store -v`
  - Expected: PASS.
- [ ] **Step 5: Commit**
  - `git add internal/store/`
  - `git commit -m "feat: add pure-Go SQLite WAL store with downsampling and retention"`

---

### Task 3: Auth, Session Cookies & Per-IP Rate Limiter

**Files:**
- Create: `internal/auth/auth.go`
- Create: `internal/auth/ratelimit.go`
- Test: `internal/auth/auth_test.go`

**Interfaces:**
- Consumes: `internal/store` (`Store`)
- Produces:
  - `const SessionCookieName = "vpsmon_session"`
  - `func GenerateRandomHex(numBytes int) (string, error)`
  - `func HashToken(raw string) string` (SHA-256 lowercase hex)
  - `func HashPassword(plain string) (string, error)` (bcrypt cost 12)
  - `func VerifyPassword(hash, plain string) bool`
  - `func EnsureBootstrapAuth(ctx context.Context, st *store.Store, envPassword string) (generatedPassword string, sessionSecret []byte, err error)`
  - `func SignSession(secret []byte, issuedAt time.Time, ttl time.Duration) string`
  - `func VerifySession(secret []byte, cookieVal string, now time.Time) bool` (HMAC-SHA256 + `hmac.Equal` + expiry check)
  - `type LoginLimiter struct`
  - `func NewLoginLimiter(maxFailures int, window time.Duration) *LoginLimiter`
  - `func (l *LoginLimiter) Allow(ip string, now time.Time) (allowed bool, retryAfter time.Duration)`
  - `func (l *LoginLimiter) RecordFailure(ip string, now time.Time)`
  - `func (l *LoginLimiter) Reset(ip string)`
  - `func ExtractClientIP(r *http.Request, trustProxy bool) string`

- [ ] **Step 1: Write failing tests in `internal/auth/auth_test.go`**
  - `TestPasswordAndTokenHelpers` (bcrypt verify pass/fail, `GenerateRandomHex(32)` length 64, deterministic `HashToken`).
  - `TestSessionSignAndVerify` (valid token passes, tampered signature fails, expired token fails).
  - `TestEnsureBootstrapAuth` (uses `envPassword` when set; generates 20-char random password once when empty; reuses existing DB hash on subsequent boots).
  - `TestLoginLimiter_LockoutAndReset` (5 failures within 15m locks 6th attempt with `retryAfter > 0`; after window passes, allowed again; `Reset` clears failures).
  - `TestExtractClientIP_TrustProxy` (**Review Focus #1:** when `trustProxy=false`, ignores spoofed `CF-Connecting-IP` and `X-Forwarded-For` and uses `RemoteAddr`; when `trustProxy=true`, honors `CF-Connecting-IP`).
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test ./internal/auth -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `internal/auth/auth.go` and `internal/auth/ratelimit.go`**
  - Use `crypto/rand`, `crypto/hmac`, `crypto/sha256`, `golang.org/x/crypto/bcrypt` (cost 12).
- [ ] **Step 4: Run test to verify it passes**
  - Run: `go test ./internal/auth -v`
  - Expected: PASS.
- [ ] **Step 5: Commit**
  - `git add internal/auth/`
  - `git commit -m "feat: add bcrypt auth, signed session cookies, and CF-aware login rate limiter"`

---

### Task 4: Pure-Go Linux Telemetry Collector

**Files:**
- Create: `internal/collector/collector.go`
- Create: `internal/collector/linux_parse.go`
- Create: `internal/collector/linux.go` (`//go:build linux`)
- Create: `internal/collector/stub_nonlinux.go` (`//go:build !linux`)
- Test: `internal/collector/linux_parse_test.go`

**Interfaces:**
- Consumes: `internal/protocol` (`HostInfo`, `Metrics`)
- Produces:
  - `type Collector interface { HostInfo(agentVersion string) (protocol.HostInfo, error); Sample() (protocol.Metrics, error) }`
  - `func New() Collector`
  - Pure parse helpers in `linux_parse.go`:
    - `type CPUTimes struct { Idle, Total uint64 }`
    - `func ParseProcStat(content string) (CPUTimes, error)`
    - `func ComputeCPUPercent(prev, curr CPUTimes) float64`
    - `func ParseProcMeminfo(content string) (memTotal, memUsed, swapTotal, swapUsed uint64, err error)`
    - `func ParseProcLoadavg(content string) (l1, l5, l15 float64, err error)`
    - `func ParseProcNetDev(content string) (rxBytes, txBytes uint64, err error)` (excludes `lo` loopback)
    - `func ComputeNetRates(prevRx, prevTx, currRx, currTx uint64, elapsedSec float64) (rxBps, txBps uint64)`
    - `func ParseProcUptime(content string) (uint64, error)`

- [ ] **Step 1: Write failing tests in `internal/collector/linux_parse_test.go`**
  - Fixture tests for `/proc/stat`, `/proc/meminfo` (using `MemAvailable`, fallback to `MemFree+Buffers+Cached`), `/proc/loadavg`, `/proc/net/dev` (skipping `lo`), `/proc/uptime`.
  - `TestComputeCPUPercent` (normal delta, zero delta returns `0`, clamped `0..100`).
  - `TestComputeNetRates_CounterResetGuard` (**Review Focus #2:** when `currRx < prevRx`, returns `0` instead of underflowing `uint64`).
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test ./internal/collector -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `collector.go`, `linux_parse.go`, `linux.go`, `stub_nonlinux.go`**
  - `linux.go` reads `/proc/*` + `syscall.Statfs("/")` without CGO or external commands.
  - `stub_nonlinux.go` returns valid local host info and synthetic metrics for Windows/macOS local dev.
- [ ] **Step 4: Run test to verify it passes (and verify Linux cross-compile)**
  - Run: `go test ./internal/collector -v`
  - Run: `$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build ./internal/collector; Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED`
  - Expected: PASS and exit code 0.
- [ ] **Step 5: Commit**
  - `git add internal/collector/`
  - `git commit -m "feat: add pure-Go Linux /proc collector with non-Linux dev stub"`

---

### Task 5: Realtime WebSocket Hub, REST/WS API & Master Binary

**Files:**
- Create: `internal/hub/hub.go`
- Create: `internal/api/router.go`
- Create: `internal/api/handlers_auth.go`
- Create: `internal/api/handlers_nodes.go`
- Create: `internal/api/handlers_metrics.go`
- Create: `internal/api/handlers_ws.go`
- Create: `cmd/master/main.go`
- Create: `cmd/master/embed.go`
- Create: `cmd/master/dist/index.html` (minimal placeholder replaced by Task 7 Vite build)
- Test: `internal/api/api_test.go`

**Interfaces:**
- Consumes: `internal/protocol`, `internal/store`, `internal/auth`
- Produces:
  - `hub.Hub`:
    - `func New(st *store.Store, persistInterval, offlineTimeout time.Duration) *Hub`
    - `func (h *Hub) LoadNodes(ctx context.Context) error`
    - `func (h *Hub) RegisterAgent(nodeID string, conn *websocket.Conn) error` (enforces max 200 agents; closes prior conn for same `nodeID`)
    - `func (h *Hub) HandleAgentMessage(ctx context.Context, nodeID string, msg protocol.AgentMessage, now time.Time)`
    - `func (h *Hub) UnregisterAgent(nodeID string, conn *websocket.Conn)`
    - `func (h *Hub) DisconnectNode(nodeID string)`
    - `func (h *Hub) RemoveNode(nodeID string)`
    - `func (h *Hub) UpsertNodeMeta(rec store.NodeRecord)`
    - `func (h *Hub) Snapshot() []protocol.NodeView`
    - `func (h *Hub) RegisterUI(conn *websocket.Conn) error` (enforces max 50 UI clients, sends initial `snapshot`)
    - `func (h *Hub) UnregisterUI(conn *websocket.Conn)`
    - `func (h *Hub) RunOfflineSweeper(ctx context.Context)` (checks every `2s`, marks `offline` when `now - lastSeen > offlineTimeout` and broadcasts `node_update`)
  - `api.Config` & `api.NewRouter(cfg Config, st *store.Store, h *hub.Hub, limiter *auth.LoginLimiter, staticFS fs.FS) http.Handler`
  - `cmd/master` CLI flags: `--listen` (default `127.0.0.1:8080`), `--db` (default `./data/vps-monitor.db`), `--trust-proxy` (default `false`), `--insecure-dev` (default `false`).

- [ ] **Step 1: Write failing integration tests in `internal/api/api_test.go`**
  - `TestAuthLoginRateLimitAndCookies`: wrong password 5x -> 6th returns `429` with `Retry-After`; valid password sets `HttpOnly`, `SameSite=Strict` cookie; `/api/auth/me` returns `200`; `/api/auth/logout` clears cookie.
  - `TestNodeCRUDAndTokenRotation`: create node returns 64-char raw token once; `GET /api/nodes` never leaks token or token hash; `PATCH` updates metadata; `POST /rotate-token` disconnects active agent (**Review Focus #4**); `DELETE` disconnects active agent and removes node.
  - `TestAgentWSAndUIBroadcast`: invalid Bearer token returns `401`; valid Bearer token streams `AgentMessage` -> UI WS receives `snapshot` + `node_update` with `online: true`; oversized >16KB frame closes agent WS (**Review Focus #5**); agent disconnect/timeout marks `online: false`.
  - `TestSecurityHeadersAndOriginCheck`: verifies `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `Content-Security-Policy`; verifies `/api/ui/ws` with mismatched `Origin: https://evil.example` returns `403` (**Review Focus #3**).
  - `TestMetricsHistoryEndpoint`: persists metrics and queries `GET /api/nodes/{id}/metrics?range=1h` -> returns `200` with points; invalid range returns `400`.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test ./internal/api -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `internal/hub/hub.go`, `internal/api/*.go`, and `cmd/master/*.go`**
  - Enforce `SetReadLimit(16 * 1024)` and `SetReadDeadline(time.Now().Add(15 * time.Second))` on agent WS.
  - Configure HTTP server timeouts (`ReadHeaderTimeout: 5s`, `IdleTimeout: 60s`), hourly SQLite retention goroutine (`7 * 86400`), and graceful SIGINT/SIGTERM shutdown.
- [ ] **Step 4: Run tests and build Master binary**
  - Run: `go test ./internal/... -v`
  - Run: `go build ./cmd/master`
  - Expected: All tests PASS, binary builds cleanly.
- [ ] **Step 5: Commit**
  - `git add internal/hub/ internal/api/ cmd/master/`
  - `git commit -m "feat: add WS hub, hardened REST/WS API, and vps-master entrypoint"`

---

### Task 6: Go Agent Binary

**Files:**
- Create: `cmd/agent/main.go`
- Create: `cmd/agent/runner.go`
- Test: `cmd/agent/runner_test.go`

**Interfaces:**
- Consumes: `internal/protocol`, `internal/collector`
- Produces:
  - `type Config struct { MasterURL, Token, Version string; Interval time.Duration }`
  - `func NormalizeWSURL(masterURL string) (string, error)` (`https://host` -> `wss://host/api/agent/ws`, `http://host` -> `ws://host/api/agent/ws`)
  - `func NextBackoff(attempt int) time.Duration` (`1s, 2s, 4s, 8s, 16s, 30s` capped at `30s`)
  - `func Run(ctx context.Context, cfg Config, col collector.Collector) error`
  - CLI flags (with env fallbacks `VPSMON_MASTER`, `VPSMON_TOKEN`): `--master`, `--token`, `--interval` (default `2s`).

- [ ] **Step 1: Write failing tests in `cmd/agent/runner_test.go`**
  - `TestNormalizeWSURL`: handles `https://status.example.com`, `https://status.example.com/`, `http://127.0.0.1:8080`, `wss://...`.
  - `TestNextBackoff`: verifies exponential growth capped at `30s`.
  - `TestAgentRun_StreamsMetricsAndReconnects`: starts `httptest.Server` WS endpoint verifying `Authorization: Bearer <token>`, receives initial `host`+`metrics` frame, drops connection once, verifies agent reconnects and streams again until context cancel.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `go test ./cmd/agent -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `cmd/agent/runner.go` and `cmd/agent/main.go`**
  - Sends `host` on first message after each connect and every `60s` thereafter; sends `metrics` every `cfg.Interval`; adds ±20% jitter to reconnect backoff.
- [ ] **Step 4: Run tests and cross-compile check**
  - Run: `go test ./cmd/agent -v`
  - Run: `$env:GOOS="linux"; $env:GOARCH="arm64"; $env:CGO_ENABLED="0"; go build -o NUL ./cmd/agent; Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED`
  - Expected: PASS and exit code 0.
- [ ] **Step 5: Commit**
  - `git add cmd/agent/`
  - `git commit -m "feat: add vps-agent binary with WS streaming and exponential backoff"`

---

### Task 7: Embedded React/Vite Dark UI, Install Scripts & GitHub Actions CI/Release

**Files:**
- Create: `web/package.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/index.html`, `web/src/index.css`, `web/src/main.tsx`
- Create: `web/src/api/client.ts` (typed REST + WS client with auto-reconnect)
- Create: `web/src/utils/format.ts` (`formatBytes`, `formatBps`, `formatUptime`, `statusColor`)
- Create: `web/src/components/LoginView.tsx`
- Create: `web/src/components/TopSummaryBar.tsx`
- Create: `web/src/components/NodeTable.tsx`
- Create: `web/src/components/MetricChart.tsx` (lightweight zero-dependency SVG chart for `1h`/`24h`/`7d`)
- Create: `web/src/components/NodeDetailDrawer.tsx`
- Create: `web/src/components/AddNodeModal.tsx`
- Create: `web/src/App.tsx`
- Create: `scripts/install-master.sh`
- Create: `scripts/install-agent.sh`
- Create: `.github/workflows/release.yml`

**Interfaces:**
- Consumes: REST API (`/api/auth/*`, `/api/nodes/*`, `/api/nodes/{id}/metrics`) and WS (`/api/ui/ws`) from Task 5.
- Produces: Production bundle built directly into `cmd/master/dist/` for `//go:embed dist/*`.

- [ ] **Step 1: Scaffold `web/` with Vite + React + TypeScript + Tailwind CSS**
  - Configure `vite.config.ts` with `build.outDir: '../cmd/master/dist'`, `build.emptyOutDir: true`, and dev proxy `/api` -> `http://127.0.0.1:8080` (with `ws: true`).
- [ ] **Step 2: Implement typed API client, formatters, and UI components**
  - Enforce Anti-AI-Slop design tokens (`#08090a`, `#121417`, `1px solid rgba(255,255,255,0.08)`, `#3b82f6` accent, `#10b981`/`#f59e0b`/`#ef4444` status, `font-mono tabular-nums` right-aligned metrics, zero italic headings, zero gradients).
  - `AddNodeModal` and `NodeDetailDrawer` (rotate token) display one-time copyable `curl -fsSL https://raw.githubusercontent.com/<REPO>/main/scripts/install-agent.sh | bash -s -- --master <origin> --token <raw_token>` with clear one-time warning.
- [ ] **Step 3: Build frontend and verify Go embed build**
  - Run: `cd web; npm install; npm run build`
  - Run: `cd ..; go test ./...; go build -o vps-master.exe ./cmd/master; go build -o vps-agent.exe ./cmd/agent`
  - Expected: `tsc` + `vite build` succeed with 0 errors; `go test ./...` PASS; both binaries build cleanly.
- [ ] **Step 4: Write `scripts/install-master.sh`, `scripts/install-agent.sh`, and `.github/workflows/release.yml`**
  - `install-master.sh`: creates `vps-master` non-root user, downloads `vps-master-linux-<arch>` from GitHub Releases, installs hardened systemd unit (`127.0.0.1:8080`, `TRUST_PROXY=true`, `NoNewPrivileges=true`, `ProtectSystem=strict`), prints Cloudflare Tunnel (`cloudflared`) setup steps.
  - `install-agent.sh`: detects `amd64`/`arm64` and Linux vs Termux, installs `vps-agent`, configures non-root systemd service (or Termux boot/nohup helper).
  - `.github/workflows/release.yml`: runs Go tests + Web build + cross-compiles `CGO_ENABLED=0` binaries for `linux/amd64` and `linux/arm64` on tag `v*`.
- [ ] **Step 5: End-to-End Local Smoke Test**
  - Start `vps-master.exe --insecure-dev --listen 127.0.0.1:18080 --db ./tmp-smoke.db` with `ADMIN_PASSWORD=test-smoke-password-123`.
  - Log in via `/api/auth/login`, create a node via `/api/nodes`, start `vps-agent.exe --master http://127.0.0.1:18080 --token <token> --interval 1s`, verify `/api/nodes` reports `online: true` with non-zero metrics, stop both processes, delete `./tmp-smoke.db` and temporary `.exe` files.
- [ ] **Step 6: Commit**
  - `git add web/ scripts/ .github/ cmd/master/dist/`
  - `git commit -m "feat: add embedded React dashboard, install scripts, and release workflow"`
