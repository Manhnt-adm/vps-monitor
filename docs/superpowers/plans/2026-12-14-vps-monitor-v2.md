# Personal VPS Monitor v2.0 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `/swarm` (or `subagent-driven-development`) to execute this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Upgrade Personal VPS Monitor from `v0.1.0` to `v2.0.0` by fixing all P0 security and 1C/1GB VPS + Termux reliability issues from the independent audit, adding the Vietnamese Card Grid UI (with Light/Dark theme toggle & Card/Table switcher), measuring live WebSocket RTT latency (`ms`), and implementing the Alert Engine (Telegram Bot) + VPS Renewal/Billing tracker.

**Architecture:** Preserves the single-binary Go Master (with embedded React/Vite SPA + pure-Go SQLite WAL) and single-binary read-only Go Agent (`CGO_ENABLED=0`). Upgrades `hub.Hub` to non-blocking per-UI-client write queues with bidirectional Ping/Pong keepalives and RTT measurement; adds an additive SQLite migration (safe upgrade from `v0.1.0` databases), session revocation epochs, bounded rate limiters, Termux-safe `/proc` collection, and a server-side Alert Engine with Telegram Bot notifications.

**Tech Stack:** Go (`1.24+`, `CGO_ENABLED=0`), `modernc.org/sqlite`, `github.com/gorilla/websocket`, `golang.org/x/crypto/bcrypt`, React 19 + TypeScript + Vite + Tailwind CSS, GitHub Actions.

**Spec & Audit:** `docs/superpowers/specs/2026-12-14-v2-audit-and-proposal.md`

---

## Global Constraints

- Pure Go (`CGO_ENABLED=0`) for both `cmd/master` and `cmd/agent`; zero CGO dependencies.
- Backward-compatible SQLite migrations: upgrading an existing `v0.1.0` DB file MUST succeed with zero data loss (`ALTER TABLE ... ADD COLUMN` guarded by column-existence checks).
- Agent v2.0 remains strictly read-only telemetry (no remote command execution; WebSSH is deferred to `v2.1`).
- Master binds `127.0.0.1:8080` by default; `offlineTimeout = 10s`; SQLite pragmas include `WAL`, `synchronous=NORMAL`, `busy_timeout=5000`, `foreign_keys=ON`, `cache_size=-4000`, `journal_size_limit=67108864`, `auto_vacuum=INCREMENTAL`.
- Security hardening: session revocation via `session_epoch`, bounded `LoginLimiter` (max 4096 IPs), `/api/agent/ws` invalid-token rate limiter, bcrypt concurrency cap (2), strict `Sec-Fetch-Site`/`Origin` + scheme check, SHA-256 `checksums.txt` verification in `install-*.sh`.
- UI: Vietnamese (`lang="vi"`), Light theme default matching reference card design + Dark theme toggle persisted in `localStorage`, Card Grid default + Table view toggle, right-aligned monospace `tabular-nums`, zero italic headings.

## Review Focus

1. **v0.1.0 → v2.0.0 DB upgrade safety:** Opening a SQLite DB created by `v0.1.0` schema MUST migrate cleanly without failing on existing columns/tables (pinned in Task 1).
2. **Session revocation on logout & password change:** A stolen cookie captured before `POST /api/auth/logout` or `POST /api/auth/change-password` MUST be rejected with `401`, and active `/api/ui/ws` sockets MUST be closed immediately (pinned in Task 2 & Task 5).
3. **Termux `EACCES` resilience:** When `/proc/stat` or `/proc/net/dev` returns `os.ErrPermission`, the Linux collector MUST return partial valid metrics (`mem`, `load`, `uptime`, `disk`) instead of failing `Sample()` (pinned in Task 3).
4. **Slow UI client isolation:** One blocked/stalled UI WebSocket client MUST NOT delay agent metric ingestion or other UI clients (pinned in Task 5).
5. **Telegram alert cooldown & recovery:** Repeated threshold breaches within the cooldown window MUST send only 1 alert; returning below threshold MUST send 1 recovery notification and clear the card's active alert list (pinned in Task 4).

---

### Task 1: Protocol v2 & Additive SQLite Store Migration

**Files:**
- Modify: `internal/protocol/types.go`, `internal/protocol/types_test.go`
- Modify: `internal/store/store.go`, `internal/store/nodes.go`, `internal/store/metrics.go`, `internal/store/store_test.go`
- Create: `internal/store/alerts.go`

**Interfaces:**
- Consumes: None
- Produces:
  - `protocol.NodeView`: adds `AccentColor string`, `Provider string`, `Price float64`, `Currency string`, `BillingCycle string`, `ExpiresAt int64`, `Notes string`, `LatencyMs int64`, `ActiveAlerts []string`.
  - `protocol.MetricPoint`: adds `LatencyMs int64` (`json:"latency_ms"`).
  - `protocol.UIMessage`: supports `type` values `"snapshot"`, `"node_update"`, `"node_created"`, `"node_updated"`, `"node_deleted"`, `"alert_event"` plus `NodeID string` (`omitempty`) and `Alert *AlertEvent` (`omitempty`).
  - `protocol.AlertConfig` (`Enabled`, `CPUThreshold`, `RAMThreshold`, `DiskThreshold`, `SwapThreshold`, `SustainSec`, `CooldownMin`, `RenewalWarnDays`, `TelegramEnabled`, `TelegramBotToken`, `TelegramChatID`).
  - `protocol.AlertEvent` (`ID`, `NodeID`, `NodeName`, `Kind`, `Severity`, `Message`, `Resolved`, `CreatedAt`).
  - `store.NodeMeta` struct for creating/updating node metadata (name, region, tags, accent_color, provider, price, currency, billing_cycle, expires_at, notes).
  - `store.Store`:
    - `PersistSampleAndTouch(ctx, nodeID string, host *protocol.HostInfo, ts int64, m protocol.Metrics, latencyMs int64) error` (single transaction).
    - `CheckpointWAL(ctx context.Context) error` (called after `PruneMetricsOlderThan`).
    - `InsertAlertEvent(ctx, ev protocol.AlertEvent) (int64, error)` and `ListAlertEvents(ctx, limit int) ([]protocol.AlertEvent, error)` and `PruneAlertEventsOlderThan(ctx, cutoffUnix int64) (int64, error)`.

- [ ] **Step 1: Write failing tests for v2 protocol & v0.1.0→v2.0.0 SQLite migration**
  - Add `TestStore_MigrateFromV1Schema` (**Review Focus #1**): create a SQLite DB with exact `v0.1.0` tables, insert 1 node + 1 metric sample, reopen with `store.Open`, verify all new columns (`accent_color`, `provider`, `price`, `currency`, `billing_cycle`, `expires_at`, `notes`, `latency_ms`) and `alert_events` table exist and old data is intact.
  - Add `TestStore_PersistSampleAndTouchAndAlerts`: test single-transaction persist, `QueryMetrics` returning `latency_ms`, `InsertAlertEvent`/`ListAlertEvents`, and `CheckpointWAL`.
- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test ./internal/protocol ./internal/store -v`
- [ ] **Step 3: Implement protocol v2 structs, SQLite 1GB pragmas, additive migrations, and `alerts.go`**
- [ ] **Step 4: Run tests to verify pass**
  - Run: `go test -count=1 ./internal/protocol ./internal/store -v`
  - Expected: PASS.

---

### Task 2: P0 Auth, Session Epoch Revocation & Bounded Rate Limiters

**Files:**
- Modify: `internal/auth/auth.go`, `internal/auth/ratelimit.go`, `internal/auth/auth_test.go`

**Interfaces:**
- Consumes: `SettingsStore` interface
- Produces:
  - `const ProxyModeNone = "none"`, `ProxyModeCloudflare = "cloudflare"`, `ProxyModeXFF = "xff"`
  - `func EnsureBootstrapAuth(ctx context.Context, st SettingsStore, envPassword string) (generatedPassword string, sessionSecret []byte, sessionEpoch int64, err error)`
  - `func SignSession(secret []byte, epoch int64, issuedAt time.Time, ttl time.Duration) string`
  - `func VerifySession(secret []byte, currentEpoch int64, cookieVal string, now time.Time) bool`
  - `func RevokeAllSessions(ctx context.Context, st SettingsStore) (int64, error)` (increments `session_epoch` in DB)
  - `func ChangeAdminPassword(ctx context.Context, st SettingsStore, currentPlain, newPlain string) (newEpoch int64, err error)` (min length 10 chars, verifies current bcrypt hash, updates hash, increments `session_epoch`)
  - `LoginLimiter`: bounded to `maxEntries = 4096` (evicts oldest entry when full).
  - `func NewTokenFailureLimiter(maxFailures int, window time.Duration) *LoginLimiter` (reused for `/api/agent/ws` invalid Bearer flood protection).
  - `func ExtractClientIP(r *http.Request, proxyMode string) string` (`cloudflare` ONLY trusts `CF-Connecting-IP`; `none` uses `RemoteAddr`; `xff` uses `CF-Connecting-IP` then `X-Forwarded-For`).

- [ ] **Step 1: Write failing tests in `internal/auth/auth_test.go`**
  - `TestSessionEpochRevocation` (**Review Focus #2**): cookie signed with epoch `1` fails verification once epoch increments to `2`.
  - `TestChangeAdminPassword`: rejects wrong current password or `<10` char new password; succeeds and increments epoch.
  - `TestLoginLimiter_BoundedMemory`: inserting 5000 unique IPs keeps map length `<= 4096`.
  - `TestExtractClientIP_ProxyModes`: verifies `"cloudflare"` ignores `X-Forwarded-For` when `CF-Connecting-IP` is absent.
- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test ./internal/auth -v`
- [ ] **Step 3: Implement auth & ratelimit upgrades**
- [ ] **Step 4: Run tests to verify pass**
  - Run: `go test -count=1 ./internal/auth -v`
  - Expected: PASS.

---

### Task 3: P0 Termux/Linux Collector Resilience & Agent v2 Upgrades

**Files:**
- Modify: `internal/collector/collector.go`, `internal/collector/linux.go`, `internal/collector/linux_parse.go`, `internal/collector/stub_nonlinux.go`, `internal/collector/linux_parse_test.go`
- Modify: `cmd/agent/main.go`, `cmd/agent/runner.go`, `cmd/agent/runner_test.go`

**Interfaces:**
- Consumes: `internal/protocol`
- Produces:
  - `collector.Options{ DiskPath string }` and `func NewWithOptions(opts Options) Collector` (keeping `func New() Collector` wrapper).
  - `collector.IsVirtualInterface(name string) bool` (filters `lo`, `docker*`, `veth*`, `br-*`, `virbr*`, `tailscale*`, `wg*`, `tun*`, `cni*`, `flannel*`).
  - `collector.DetectDiskPath(override string) string` (uses override if non-empty, else `$PREFIX` if set & exists on Termux, else `/data` if Android, else `/`).
  - `cmd/agent`: `--disk-path` flag (`VPSMON_DISK_PATH`), `var version = "dev"` (overrideable via `-ldflags -X main.version=...`), WS read deadline (`35s`) refreshed on server Ping/Pong, slow `5m` backoff on HTTP `401` auth rejection.

- [ ] **Step 1: Write failing tests**
  - `TestParseProcNetDev_FiltersVirtualNICs`: skips `lo`, `docker0`, `veth123`, `br-abc`, `tailscale0`, `wg0` and sums only physical `eth0`/`ens3`.
  - `TestCollector_TermuxEACCESFallback` (**Review Focus #3**): injectable reader returning `os.ErrPermission` for `/proc/stat` and `/proc/net/dev` still succeeds with valid `mem`, `load`, `uptime`, `disk`.
  - `TestAgentRun_SlowBackoffOn401`: verifies HTTP `401` handshake returns `ErrUnauthorized` and triggers slow backoff path.
- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test ./internal/collector ./cmd/agent -v`
- [ ] **Step 3: Implement collector & agent upgrades (including 250ms initial CPU/net warm-up prime and `st.Bavail`)**
- [ ] **Step 4: Run tests & Linux ARM64 cross-compile**
  - Run: `go test -count=1 ./internal/collector ./cmd/agent -v`
  - Run: `$env:GOOS="linux"; $env:GOARCH="arm64"; $env:CGO_ENABLED="0"; go build -o NUL ./cmd/agent; Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED`
  - Expected: PASS and exit code 0.

---

### Task 4: Alert Engine & Telegram Bot Notifier

**Files:**
- Create: `internal/alerts/engine.go`
- Create: `internal/alerts/telegram.go`
- Test: `internal/alerts/engine_test.go`

**Interfaces:**
- Consumes: `internal/protocol`, `internal/store`
- Produces:
  - `type Notifier interface { Send(ctx context.Context, text string) error }`
  - `type TelegramNotifier struct` (`NewTelegramNotifier(botToken, chatID string, client *http.Client) *TelegramNotifier`)
  - `func DefaultAlertConfig() protocol.AlertConfig` (CPU 90%, RAM 85%, Disk 85%, Swap 85%, Sustain 30s, Cooldown 15m, RenewalWarn 7d)
  - `type Engine struct`
  - `func NewEngine(st *store.Store, onEvent func(protocol.AlertEvent)) *Engine`
  - `func (e *Engine) LoadConfig(ctx context.Context) (protocol.AlertConfig, error)`
  - `func (e *Engine) SaveConfig(ctx context.Context, cfg protocol.AlertConfig) error` (preserves existing `TelegramBotToken` if incoming token is `""` or masked `"***"`)
  - `func (e *Engine) EvaluateNode(ctx context.Context, node protocol.NodeView, now time.Time) []string` (returns live Vietnamese active alert strings for the card UI, fires Telegram + persists `alert_events` respecting sustain, cooldown, and recovery)
  - `func (e *Engine) TestTelegram(ctx context.Context) error`

- [ ] **Step 1: Write failing tests in `internal/alerts/engine_test.go`**
  - `TestAlertEngine_SustainCooldownAndRecovery` (**Review Focus #5**): brief spike <30s does not fire; sustained >=30s fires 1 alert and populates `ActiveAlerts`; repeat within 15m cooldown does not re-send; drop below threshold sends 1 recovery notification and clears `ActiveAlerts`.
  - `TestAlertEngine_OfflineAndRenewal`: offline transition fires alert; `expires_at` within 7 days adds renewal warning string.
  - `TestTelegramNotifier_Send`: uses `httptest.Server` to verify `POST /bot<token>/sendMessage` JSON payload and non-200 error handling.
- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test ./internal/alerts -v`
- [ ] **Step 3: Implement `internal/alerts/engine.go` and `internal/alerts/telegram.go`**
- [ ] **Step 4: Run tests to verify pass**
  - Run: `go test -count=1 ./internal/alerts -v`
  - Expected: PASS.

---

### Task 5: Non-Blocking Hub, WS RTT Ping/Pong & v2 API + Master Entrypoint

**Files:**
- Modify: `internal/hub/hub.go`
- Modify: `internal/api/router.go`, `internal/api/handlers_auth.go`, `internal/api/handlers_nodes.go`, `internal/api/handlers_metrics.go`, `internal/api/handlers_ws.go`, `internal/api/api_test.go`
- Create: `internal/api/handlers_alerts.go`
- Modify: `cmd/master/main.go`

**Interfaces:**
- Consumes: `internal/protocol`, `internal/store`, `internal/auth`, `internal/alerts`
- Produces:
  - `hub.Hub`:
    - Per-UI-client bounded channel (`chan []byte`, cap 32) + writer goroutine + `25s` Ping/Pong keepalive; full channel drops slow client without blocking agents (**Review Focus #4**).
    - Server→Agent Ping every `10s` with Pong handler recording live `rtt_ms` (`LatencyMs`).
    - Stamps `metric_samples.ts` using Master clock `now.Unix()` (clamping/ignoring agent clock skew).
    - `BroadcastNodeCreated(node)`, `BroadcastNodeUpdated(node)`, `BroadcastNodeDeleted(nodeID)`, `BroadcastAlert(ev)`, `DisconnectAllUI()`.
  - New/updated REST routes in `internal/api`:
    - `POST /api/auth/change-password`
    - `GET /api/settings/alerts` (masks `telegram_bot_token` as `"***"` when set)
    - `PUT /api/settings/alerts`
    - `POST /api/settings/alerts/test-telegram`
    - `GET /api/alerts?limit=50`
    - Extended `POST/PATCH /api/nodes` with length limits (`name <= 80`, `region <= 40`, `tags <= 200`, `provider <= 80`, `notes <= 500`, `accent_color` allowlist `emerald|amber|purple|blue|rose|slate`).
  - `cmd/master/main.go`: `offlineTimeout = 10s`, boot-time retention prune, `--proxy-mode` flag (`none|cloudflare|xff`, default `none`, `--trust-proxy` aliases to `cloudflare`), `var version = "dev"`, bcrypt concurrency semaphore (cap 2), `/api/agent/ws` invalid-token rate limiter.

- [ ] **Step 1: Write failing integration tests in `internal/api/api_test.go`**
  - Update existing tests for `session_epoch` and add:
    - `TestLogoutAndPasswordChangeRevokeSessionsAndWS` (**Review Focus #2**).
    - `TestSlowUIClientDoesNotBlockBroadcast` (**Review Focus #4**).
    - `TestCSRFStrictOriginAndSecFetchSite` (rejects missing Origin with `Sec-Fetch-Site: cross-site` and rejects `http://` origin when `!InsecureDev`).
    - `TestAlertsConfigAndEventsEndpoints` (GET masks bot token, PUT preserves masked token, GET `/api/alerts` returns events).
    - `TestNodeBillingFieldsAndValidation` (rejects oversized `name` > 80 chars, persists `accent_color`, `provider`, `price`, `expires_at`).
- [ ] **Step 2: Run tests to verify failure**
  - Run: `go test ./internal/api -v`
- [ ] **Step 3: Implement `hub.go`, `internal/api/*.go`, and `cmd/master/main.go`**
- [ ] **Step 4: Run all Go tests and cross-compile Master**
  - Run: `go test -count=1 ./internal/... ./cmd/... -v`
  - Run: `$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o NUL ./cmd/master; Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED`
  - Expected: All PASS, exit code 0.

---

### Task 6: Vietnamese Card Grid UI, Light/Dark Theme & Settings/Billing Modals

**Files:**
- Modify: `web/index.html`, `web/src/index.css`, `web/src/api/client.ts`, `web/src/utils/format.ts`, `web/src/App.tsx`
- Create: `web/src/components/NodeCardGrid.tsx`, `web/src/components/SettingsModal.tsx`
- Modify: `web/src/components/LoginView.tsx`, `web/src/components/TopSummaryBar.tsx`, `web/src/components/NodeTable.tsx`, `web/src/components/NodeDetailDrawer.tsx`, `web/src/components/AddNodeModal.tsx`, `web/src/components/MetricChart.tsx`

**Interfaces:**
- Consumes: v2 REST API + WS events (`snapshot`, `node_update`, `node_created`, `node_updated`, `node_deleted`, `alert_event`).
- Produces: Embedded production bundle in `cmd/master/dist/`.

- [ ] **Step 1: Theme tokens & API client upgrades**
  - Define semantic CSS variables in `web/src/index.css` for **Light theme** (default matching uploaded reference: `#f8fafc` canvas, `#ffffff` cards, `#e2e8f0` subtle borders, crisp dark text `#0f172a`, emerald/amber/purple/blue/rose card top borders) and **Dark theme** (`#08090a` canvas, `#121417` cards, `rgba(255,255,255,0.08)` borders), toggled via `data-theme="light"|"dark"` saved in `localStorage`.
  - Update `web/src/api/client.ts` with v2 types (`latency_ms`, `active_alerts`, billing fields, alerts settings, change-password), live `node_created`/`node_updated`/`node_deleted` handling, and WS `1006` session-expiry check (`api.me()` on disconnect).
- [ ] **Step 2: Build `NodeCardGrid.tsx` (matching reference image) & Vietnamese localization**
  - TopSummaryBar: `X/Y máy đang chạy · Tổng N nhân · M GB RAM · K cảnh báo`, Refresh button, search input, **Thẻ / Bảng** toggle, **Sáng / Tối** toggle, `Cài đặt`, `+ Thêm máy`, `Đăng xuất`.
  - `NodeCardGrid.tsx`: 3-column responsive grid; each card shows colored top accent border, status dot + Name + `Đang chạy · 150 ms` / `Đang xem` / `Ngoại tuyến` badge, subtitle (`hostname · region`), CPU bar (`X% · N nhân`), RAM bar (`X% · used / total`), Ổ đĩa bar (`X% · used / total`), 3 mini-stat boxes (`Tải 1/5/15p`, `Đã chạy`, `Swap`), alert status line (`Không có cảnh báo.` or active alerts), optional renewal countdown pill, and bottom `Mở máy này →` / `Đang xem máy này` button.
- [ ] **Step 3: Build `SettingsModal.tsx` & update `AddNodeModal`, `NodeDetailDrawer`, `NodeTable`, `LoginView`**
  - `SettingsModal.tsx`: tabs for **Cảnh báo & Telegram** (thresholds, bot token, chat ID, `Gửi thử Telegram`, recent alert log), **Chi phí VPS** (monthly cost summary), and **Đổi mật khẩu**.
  - `AddNodeModal.tsx` & `NodeDetailDrawer.tsx`: Vietnamese labels, color picker (`accent_color`), billing fields (`provider`, `price`, `currency`, `billing_cycle`, `expires_at`, `notes`), latency `ms` chart in Drawer, live 1s relative-time ticker.
- [ ] **Step 4: Build frontend & verify 0 TS/Vite errors**
  - Run: `cd web; npm run build`
  - Expected: `tsc -b && vite build` succeeds cleanly and populates `cmd/master/dist/`.

---

### Task 7: P0 Supply-Chain Hardening for Install Scripts & GitHub Actions

**Files:**
- Modify: `scripts/install-master.sh`
- Modify: `scripts/install-agent.sh`
- Modify: `.github/workflows/release.yml`
- Modify: `go.mod` (align Go version cleanly with CI)

**Interfaces:**
- Consumes: GitHub Release `checksums.txt` and `vps-master-linux-{amd64,arm64}` / `vps-agent-linux-{amd64,arm64}`.
- Produces: Hardened, idempotent install/upgrade scripts and reproducible release workflow.

- [ ] **Step 1: Harden `scripts/install-master.sh` and `scripts/install-agent.sh`**
  - Download `checksums.txt` alongside binary and verify SHA-256 (`sha256sum`) before installing (fail closed on mismatch!).
  - Use `systemctl restart` on upgrade (after `systemctl enable`).
  - Fix Termux in `install-agent.sh`: write PID file (`~/.vps-agent/agent.pid`), kill only that PID (never `pkill -f`), install binary atomically via `mktemp` + `mv`, write env file safely without shell injection (`grep`/`cut` or `printf '%q'`).
  - Pass `--proxy-mode cloudflare` in `install-master.sh` systemd unit.
- [ ] **Step 2: Update `.github/workflows/release.yml` & `go.mod`**
  - Inject `-ldflags="-s -w -X main.version=${{ github.ref_name }}"` for both `vps-master` and `vps-agent`.
  - Ensure `go-version-file: go.mod` in `actions/setup-go` so CI always matches `go.mod` cleanly.
- [ ] **Step 3: Full Verification (Go Tests + 4x Linux Builds + E2E Smoke + Browser Visual Check)**
  - Run: `go test -count=1 ./...` & `go vet ./...`
  - Cross-compile all 4 Linux binaries (`CGO_ENABLED=0`)
  - Run live E2E smoke test + browser visual test in both **Light** and **Dark** themes!
