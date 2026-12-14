# Personal VPS Monitor v2.1.0 Implementation Plan

> **For agentic workers:** Execute in 2 parallel phases using `/swarm` workers (`gemini-4-hydrogen-medium`) with strict file ownership boundaries. Verify with uncached `go test -count=1 ./...`, `go vet ./...`, `npm run build`, 4x Linux static cross-compile, `bash -n`, and live Browser visual verification before committing and tagging `v2.1.0`.

**Goal:** Elevate Personal VPS Monitor from `v2.0.0` to a polished, enterprise-grade `v2.1.0` featuring:
1. **UI/UX Overhaul** (resolving all live `https://topautomation.io.vn/` visual/UX flaws + `ui-critic` findings: `lucide-react` icons, `Inter` + `JetBrains Mono`, WCAG AA Light/Dark contrast, anti-FOUC, compact header + filter/group toolbar, upgraded cards & sortable table, 4-tab `NodeDetailDrawer`, Toast notifications, Skeleton loading, keyboard shortcuts, `vv2.0.0` fix, `sudo bash` copy command + HTTP clipboard fallback).
2. **Per-VPS Read-Only Services & Top Processes Monitor** (`/proc` Top 20 CPU/RAM processes with mandatory Agent-side secret redaction, `systemd` `running`/`failed` services, opt-in/auto-detect Docker containers, stored **in Hub RAM only** — 0 SQLite writes).
3. **Zero-Trust 1-Click Agent Auto-Update** (Master exposes `master_version`, 1-command `scripts/update-master.sh`, Web UI shows version drift + per-node / update-all buttons, Master sends **version tag only** over WS, Agent downloads from pinned GitHub repo, verifies SHA-256 `checksums.txt` + `--version` pre-flight, atomic swaps in `/var/lib/vps-agent/bin`, restarts via `syscall.Exec` supporting both Linux systemd and Termux Android, and auto-rolls back on startup crash).
4. **Disk I/O + CPU IOWait% + 24h Uptime%** (additive metrics from `/proc/diskstats` and `/proc/stat`).
5. **v2.0.0 Backend Hardening Fixes** (async Telegram queue preventing WS blocking/false offline cascades, suppress offline alert on intentional node delete, `alerts.Engine.RemoveNode`, periodic 1h renewal sweep for offline nodes, SQLite batched prune + `incremental_vacuum`, `TelegramBotToken` clear fix, Termux `EACCES` fallback on `/proc/loadavg` & `/proc/uptime`).

---

## Architecture & Security Invariants

1. **Zero-Trust Read-Only Telemetry:** No Web SSH, no remote service restart/stop, no arbitrary shell execution. Services & Processes tabs are strictly read-only.
2. **Zero-Trust Auto-Update:** Master NEVER sends a download URL. Payload is strictly `{"type":"command","id":"<id>","action":"self_update","target_version":"vX.Y.Z"}`. Agent enforces `^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`, blocks downgrades, downloads only from pinned `https://github.com/Manhnt-adm/vps-monitor/releases/download/<tag>/`, and verifies SHA-256 against `checksums.txt` using `subtle.ConstantTimeCompare`.
3. **Non-Root Systemd Hardening Preserved:** Binary moves from `/usr/local/bin/vps-agent` to `/var/lib/vps-agent/bin/vps-agent` (`vps-agent:vps-agent`). Unit keeps `User=vps-agent`, `ProtectSystem=strict`, `NoNewPrivileges=true`, `ProtectHome=true`, `PrivateTmp=true`, `CapabilityBoundingSet=`, adding only `ReadWritePaths=/var/lib/vps-agent`.
4. **1C/1GB RAM Safety:** `RuntimeSnapshot` (processes/services/containers) is held **in Hub RAM only** (overwritten every 20s, ~8KB/node -> ~160KB for 20 nodes), NEVER written to SQLite. Agent WS read limit raised from 16KB to 64KB with hard caps in `protocol.Validate()`.
5. **Backward Compatibility:** v2.0.0 agents remain 100% compatible with v2.1.0 Master (new metric fields are `omitempty`, missing runtime snapshot degrades gracefully in UI).

---

## File Ownership & Execution Phases

### Phase 1 (4 Parallel Workers — Zero File Overlap)

#### Worker 1: `v21-protocol-store`
- **Owns:** `internal/protocol/types.go`, `internal/protocol/types_test.go`, `internal/store/metrics.go`, `internal/store/store_test.go`
- **Tasks:**
  1. Extend `protocol.Metrics` with additive fields:
     - `CPUIOWaitPercent float64 ` + "`json:\"cpu_iowait_percent,omitempty\"`"
     - `DiskReadBps int64 ` + "`json:\"disk_read_bps,omitempty\"`"
     - `DiskWriteBps int64 ` + "`json:\"disk_write_bps,omitempty\"`"
  2. Add runtime & update protocol types in `internal/protocol/types.go`:
     - `ProcessInfo` (`PID int`, `Name string`, `State string`, `CPUPercent float64`, `MemBytes int64`, `MemPercent float64`, `Cmdline string`)
     - `ServiceInfo` (`Name string`, `ActiveState string`, `SubState string`, `Description string`)
     - `ContainerInfo` (`ID string`, `Name string`, `Image string`, `State string`, `Status string`)
     - `RuntimeCapabilities` (`Systemd bool`, `Docker bool`, `Processes bool`)
     - `RuntimeSnapshot` (`CollectedAt int64`, `Capabilities RuntimeCapabilities`, `Processes []ProcessInfo`, `Services []ServiceInfo`, `Containers []ContainerInfo`)
     - `AgentUpdateStatus` (`CommandID string`, `TargetVersion string`, `State string`, `Error string`, `UpdatedAt int64`)
     - `MasterCommand` (`Type string`, `ID string`, `Action string`, `TargetVersion string`)
  3. Extend `AgentMessage` to support `Type` in `{"metrics", "runtime", "update_status"}` with `Runtime *RuntimeSnapshot` and `UpdateStatus *AgentUpdateStatus`. Enforce hard caps in `Validate()`:
     - `metrics`: validate non-negative `DiskReadBps`, `DiskWriteBps`, `CPUIOWaitPercent` in `[0, 100]`.
     - `runtime`: max 25 processes, max 60 services, max 40 containers; truncate/reject `cmdline > 256` bytes.
     - `update_status`: validate `State` in `{"idle", "downloading", "verifying", "restarting", "failed"}`.
  4. Extend `NodeView` with `UpdateStatus *AgentUpdateStatus` and `Uptime24hPercent *float64`.
  5. Extend `UIMessage` with `MasterVersion string`, `Runtime *RuntimeSnapshot`, `UpdateStatus *AgentUpdateStatus` (types: `"snapshot"`, `"node_update"`, `"node_created"`, `"node_updated"`, `"node_deleted"`, `"alert_event"`, `"agent_update_status"`).
  6. Add `CompareSemver(a, b string) int` and `IsValidReleaseTag(v string) bool` helpers in `internal/protocol/types.go` (shared by Master, Agent, tests).
  7. In `internal/store/metrics.go`:
     - Update `PruneMetricsOlderThan` to delete in batches (`DELETE FROM metric_samples WHERE rowid IN (SELECT rowid FROM metric_samples WHERE ts < ? LIMIT 5000)`) in a loop until 0 rows affected, then run `PRAGMA incremental_vacuum(200)`.
     - Add `NodeUptime24h(ctx context.Context, nodeID string, now int64) (float64, bool, error)` computing percentage of 5-minute buckets in the last 24h that have at least 1 sample (returns `hasData=false` if no samples exist).
  8. Add unit tests in `internal/protocol/types_test.go` and `internal/store/store_test.go`.

#### Worker 2: `v21-collector`
- **Owns:** `internal/collector/*`
- **Tasks:**
  1. `internal/collector/collector.go`: Add `CollectRuntime(ctx context.Context) (protocol.RuntimeSnapshot, error)` to `Collector` interface.
  2. `internal/collector/linux_parse.go` & `internal/collector/proc.go`:
     - Separate `iowait` from `idle` in CPU delta calculation and populate `Metrics.CPUIOWaitPercent`.
     - Add `/proc/diskstats` parser computing `DiskReadBps` & `DiskWriteBps` (512-byte sectors/sec, skipping virtual/partition devices: skip `loop*`, `ram*`, `zram*`, and skip partitions like `sda1`/`nvme0n1p1` when whole disk `sda`/`nvme0n1` is present; graceful fallback to 0 on `EACCES`/`ENOENT`).
     - Fix Termux `EACCES` fallback for `/proc/loadavg` and `/proc/uptime` in `proc.go` (return 0 instead of failing `Sample()`).
  3. `internal/collector/redact.go`:
     - Implement `RedactCmdline(raw string) string`:
       - Replaces NUL bytes with spaces, collapses whitespace.
       - Masks values for sensitive flags (`--token`, `--password`, `--passwd`, `--pass`, `--secret`, `--api-key`, `--apikey`, `--auth`, `--key`, `-p`, `-k`) in both `--flag=VAL` and `--flag VAL` forms.
       - Masks `Bearer <token>`, URL credentials (`://user:pass@host` -> `://***:***@host`), and inline env assignments matching `(?i)(TOKEN|SECRET|PASSWORD|PASSWD|API_KEY|APIKEY|AUTH|PRIVATE_KEY)=[^\s]+`.
       - Truncates to 160 runes (`...`).
  4. `internal/collector/runtime_parse.go` & `internal/collector/runtime_linux.go`:
     - Pure Go `/proc/<pid>/{stat,statm,comm,cmdline}` scanner with `prevProcTicks map[int]uint64` + `prevTotalTicks uint64`, dead-PID cleanup, ignoring per-PID `EACCES`/`ENOENT` (Termux safe). Returns union of Top 15 CPU + Top 15 RAM deduped (capped at 20, sorted by CPU desc then RAM desc), with `RedactCmdline` applied.
     - Systemd collector: if `/run/systemd/system` exists, run `systemctl list-units --type=service --state=running,failed --no-pager --no-legend --plain` with 2s `exec.CommandContext` timeout. Parse into `[]protocol.ServiceInfo`, sort `failed` first, cap at 60.
     - Docker collector: check `VPSMON_DOCKER_HOST` or `/var/run/docker.sock`; if accessible, HTTP GET `http://docker/containers/json?all=1` over Unix socket (2s timeout, limit body 512KB), parse into `[]protocol.ContainerInfo` (cap at 40). On `ENOENT`/`EACCES`, silently set `Capabilities.Docker = false`.
  5. `internal/collector/stub_nonlinux.go`: Implement `CollectRuntime` returning mock/empty `RuntimeSnapshot` so Windows/macOS builds and tests compile cleanly.
  6. Unit tests for `RedactCmdline`, `/proc/diskstats` parser, `iowait` calculation, `systemctl` output parser, and `/proc/<pid>` parser.

#### Worker 3: `v21-alerts`
- **Owns:** `internal/alerts/*`
- **Tasks:**
  1. Refactor `Engine` in `internal/alerts/engine.go` to dispatch Telegram notifications via a non-blocking bounded async queue (`notifyCh chan string`, cap 64) processed by a dedicated background worker goroutine (with independent 8s HTTP timeout per message). If queue is full, log & drop rather than blocking WS goroutines. Add `Close()` method to cleanly stop the worker.
  2. Add `RemoveNode(nodeID string)` to `Engine` to delete stale per-node alert tracking state from `e.nodes`.
  3. Add `EvaluateRenewalAll(ctx context.Context, nodes []protocol.NodeView)` so offline nodes still trigger renewal warnings on a periodic 1h ticker.
  4. Fix `UpdateConfig` token clearing: preserve existing `TelegramBotToken` ONLY when incoming token is `"***"`; when incoming token is `""`, clear it.
  5. Update & add unit tests in `internal/alerts/engine_test.go` covering async non-blocking delivery, `RemoveNode`, `EvaluateRenewalAll` on offline node, and token clear vs `"***"` mask.

#### Worker 4: `v21-ops-scripts`
- **Owns:** `scripts/install-master.sh`, `scripts/install-agent.sh`, `scripts/update-master.sh`
- **Tasks:**
  1. `scripts/install-agent.sh`:
     - On Linux systemd: install binary to `/var/lib/vps-agent/bin/vps-agent` (create `/var/lib/vps-agent/bin` owned by `vps-agent:vps-agent` `0750`, binary `0755`).
     - Update systemd unit `ExecStart=/var/lib/vps-agent/bin/vps-agent ...`, keep `User=vps-agent`, `ProtectSystem=strict`, `NoNewPrivileges=true`, `ProtectHome=true`, `PrivateTmp=true`, `CapabilityBoundingSet=`, `RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX`, and add `ReadWritePaths=/var/lib/vps-agent`, `Restart=always`, `RestartSec=3`.
     - If legacy `/usr/local/bin/vps-agent` exists from v2.0.0, cleanly remove it during upgrade.
     - On Termux: keep `$PREFIX/bin/vps-agent` (writable, exec-allowed).
  2. `scripts/install-master.sh`:
     - Support `--upgrade` flag: only download latest release, verify SHA-256 `checksums.txt`, atomic replace `/usr/local/bin/vps-master`, and `systemctl restart vps-master` without overwriting `/etc/systemd/system/vps-master.service` or `/etc/vps-master/env`.
     - Store `PROXY_MODE` / `LISTEN_ADDR` in `/etc/vps-master/env` on fresh install so upgrades preserve user configuration.
  3. Create `scripts/update-master.sh`:
     - Simple 1-command upgrade script (`curl -fsSL https://raw.githubusercontent.com/Manhnt-adm/vps-monitor/main/scripts/update-master.sh | sudo bash`) that fetches latest release tag, verifies SHA-256, swaps `/usr/local/bin/vps-master`, restarts `vps-master`, and prints old -> new version.
  4. Verify all 3 scripts pass `bash -n`.

---

### Phase 2 (3 Parallel Workers — After Phase 1 Passes `go test`)

#### Worker 5: `v21-agent`
- **Owns:** `cmd/agent/*`
- **Tasks:**
  1. `cmd/agent/main.go`:
     - Add `--version` flag (prints `version` and exits 0) and `--update-repo` (default `Manhnt-adm/vps-monitor`, build-time injectable via `var updateRepo = "Manhnt-adm/vps-monitor"`).
     - On startup, call `CheckPendingUpdateRollback(version)` before starting `Run`: if `.updating` marker exists and `attempts >= 2`, restore `.bak` and `syscall.Exec` previous binary.
  2. `cmd/agent/updater.go`, `cmd/agent/updater_unix.go`, `cmd/agent/updater_nonunix.go`:
     - Implement Zero-Trust `SelfUpdate(ctx, targetVersion, currentVersion, repo, onStatus)`:
       - Validate `protocol.IsValidReleaseTag(targetVersion)`.
       - Reject if `protocol.CompareSemver(targetVersion, currentVersion) <= 0`.
       - Build fixed URLs: `https://github.com/<repo>/releases/download/<tag>/checksums.txt` and `.../vps-agent-linux-<GOARCH>`.
       - Report `downloading` -> fetch `checksums.txt` (64KB limit) & binary (50MB limit, 120s timeout) into `<exeDir>/.vps-agent.new`.
       - Report `verifying` -> SHA-256 compare (`subtle.ConstantTimeCompare`), `chmod 0755`, run `<new> --version` (5s timeout) and verify output matches `targetVersion`.
       - Atomic swap: `os.Rename(exe, exe+".bak")`, `os.Rename(new, exe)`, write `<exeDir>/.updating` JSON (`{prev_version, target_version, attempts: 1}`).
       - Report `restarting` -> small 300ms flush delay -> call `execSelf(exe, os.Args, os.Environ())` (`syscall.Exec` on Unix; rollback `.bak` -> `exe` immediately if `Exec` fails).
     - `ClearUpdateMarker()` called after first successful WS metric frame is sent.
  3. `cmd/agent/runner.go`:
     - Guard all WS writes with a `sync.Mutex` so metrics, runtime, and `update_status` frames never race.
     - Add runtime ticker (every 20s + once immediately after connect) sending `protocol.AgentMessage{Type: "runtime", TS: ..., Runtime: &snap}`.
     - In WS read loop, parse `protocol.MasterCommand`; on `action == "self_update"`, launch guarded async update goroutine (single-flight lock so duplicate commands are ignored) reporting `update_status` frames back to Master.
  4. Unit tests in `cmd/agent/updater_test.go` and `cmd/agent/runner_test.go` (using `httptest.Server` mock for checksums/binary/bad-hash/downgrade-rejection/invalid-tag).

#### Worker 6: `v21-master`
- **Owns:** `cmd/master/main.go`, `internal/hub/hub.go`, `internal/api/*`
- **Tasks:**
  1. `cmd/master/main.go`:
     - Pass `version` into `hub.New(...)` (or `h.SetMasterVersion(version)`) and `api.Config{MasterVersion: version}`.
     - Close `alertEngine.Close()` on graceful shutdown.
     - Start 1h renewal sweep goroutine calling `alertEngine.EvaluateRenewalAll(ctx, h.Snapshot())`.
  2. `internal/hub/hub.go`:
     - Add `send chan []byte` (cap 16) + `writerLoop` to `agentConn` so `pingLoop` and `SendAgentCommand` serialize all writes cleanly without race conditions.
     - Store `runtime *protocol.RuntimeSnapshot` and `updateStatus *protocol.AgentUpdateStatus` in `nodeState` (RAM only, 0 SQLite writes).
     - Handle `AgentMessage` types `"runtime"` (store in `nodeState.runtime`) and `"update_status"` (store in `nodeState.updateStatus`, broadcast `UIMessage{Type: "agent_update_status", NodeID, UpdateStatus}`).
     - Include `MasterVersion` on WS `snapshot` `UIMessage`, and populate `NodeView.UpdateStatus` + cached/computed `Uptime24hPercent`.
     - Add `GetNodeRuntime(nodeID string) (*protocol.RuntimeSnapshot, bool)`, `TriggerAgentUpdate(nodeID string) error`, and `TriggerUpdateAllAgents() ([]string, error)` (staggered 2s apart in background goroutine).
     - Fix `RemoveNode(id)`: close agent WS **without** firing offline alert, and call `alertEngine.RemoveNode(id)`.
  3. `internal/api/`:
     - Raise Agent WS `wsReadLimit` to `64 * 1024`.
     - Include `master_version` in `GET /api/health` and `GET /api/auth/me`.
     - Add authenticated routes:
       - `GET /api/nodes/{id}/runtime`
       - `POST /api/nodes/{id}/update-agent`
       - `POST /api/nodes/update-all-agents`
     - Fix `handleDeleteNode` to call `s.hub.RemoveNode(id)` directly (eliminating false offline Telegram alert on delete).
  4. Add tests in `internal/api/router_test.go` covering `master_version`, `/runtime`, `/update-agent`, and delete-without-offline-alert.

#### Worker 7: `v21-ui`
- **Owns:** `web/*`
- **Tasks:**
  1. Install `lucide-react` in `web/`.
  2. `web/index.html` & `web/src/index.css`:
     - Load `Inter` & `JetBrains Mono` from Google Fonts with clean fallback.
     - Add inline anti-FOUC `<script>` in `<head>` setting `data-theme` from `localStorage` or `prefers-color-scheme`.
     - Define WCAG AA >= 4.5:1 semantic CSS tokens for both Light & Dark (`--status-ok`, `--status-ok-bg`, `--status-warn`, `--status-warn-bg`, `--status-err`, `--status-err-bg`, readable `--text-muted`).
  3. `web/src/api/client.ts` & `web/src/utils/format.ts`:
     - Add TypeScript types for `ProcessInfo`, `ServiceInfo`, `ContainerInfo`, `RuntimeSnapshot`, `AgentUpdateStatus`, `master_version`, `cpu_iowait_percent`, `disk_read_bps`, `disk_write_bps`, `uptime_24h_percent`.
     - Add API functions: `fetchNodeRuntime(id)`, `triggerAgentUpdate(id)`, `triggerUpdateAllAgents()`.
     - Add `formatVersion(v)` (prevents `vv2.0.0`), `compareSemver(a, b)`, `copyTextWithFallback(text)` (supports HTTP via hidden `textarea` + `execCommand('copy')`).
     - Update `buildInstallCommand` Linux tab to use `curl -fsSL ... | sudo bash -s -- ...`.
  4. `web/src/components/TopSummaryBar.tsx` + Sub-toolbar:
     - Compact 52px top header with `lucide-react` icons, sans-serif Vietnamese labels + bold `tabular-nums` numbers, no wrapping at 1280px or 1021px.
     - Sub-toolbar: Status filter pills (`Tất cả`, `Đang chạy`, `Ngoại tuyến`, `Cảnh báo`), Group-by selector (`Không nhóm`, `Khu vực`, `Nhà cung cấp`, `Trạng thái`), Search input with `/` hint, `Thẻ / Bảng` icon toggle, and **"Cập nhật X Agent"** action pill when `masterVersion` > online agents.
  5. `web/src/components/NodeCardGrid.tsx`:
     - Smooth top accent bar (`div` inside `overflow-hidden rounded-xl`), clickable full card, bold `%` vs muted capacity, `min-w-[6px]` live dot at 0%, borderless mini-stats (2-decimal Load Avg, Uptime, Swap `used/total`), deduplicated offline state + `Cài đặt Agent →` CTA if `last_seen_at === 0`, outdated Agent badge (`v2.0.0 → v2.1.0`).
  6. `web/src/components/NodeTable.tsx`:
     - Fix column labels (`TRẠNG THÁI` vs `ĐÃ CHẠY`), sortable columns, sticky first column on mobile, clean width fit without clipping at 1021px.
  7. `web/src/components/NodeDetailDrawer.tsx` & `web/src/components/MetricChart.tsx`:
     - `role="dialog"`, `aria-modal="true"`, backdrop click + `Esc` close, body scroll lock, smooth slide-in.
     - Header with `formatVersion`, live latency, and 1-click **Cập nhật Agent** button showing realtime `update_status`.
     - **4 Tabs**:
       1. `Tổng quan & Biểu đồ`: Full specs including **Ổ đĩa + Disk I/O (Đọc/Ghi) + CPU IOWait% + Uptime 24h**, Billing badge, 2×2 Chart Grid with gradient area fill, responsive SVG (ResizeObserver or non-distorted layout), touch support, unified empty state.
       2. `Dịch vụ` (Read-Only): Search + status filter (`Tất cả`, `Đang chạy`, `Lỗi`), Systemd units (`failed` pinned top) + Docker containers (auto-shown if available, clean info note if Termux/disabled).
       3. `Tiến trình` (Read-Only): Search by name/PID, sort by `CPU%` / `RAM`, flat high-density table with `tabular-nums`, micro-bars, redacted `cmdline` tooltip/expand.
       4. `Cấu hình & Agent`: Agent version & update panel, Rotate Token + Copy Command (`sudo bash`, auto-reset 2s), Edit metadata/billing form, Danger Zone (Delete).
  8. `web/src/components/ToastContainer.tsx` & `web/src/App.tsx`:
     - Connect WS `alert_event` & `agent_update_status` to live Toast notifications.
     - Add Skeleton loading cards/rows on initial boot.
     - Add keyboard shortcuts (`/`, `Esc`, `R`, `G`, `T`) when not focused in inputs.
  9. Build `cd web && npm run build` (output into `cmd/master/dist/`).

---

## Verification Checklist (Mandatory Before Tagging `v2.1.0`)

1. `go test -count=1 ./internal/... ./cmd/... -v` — 100% PASS.
2. `go vet ./...` — 0 warnings.
3. `cd web; npm run build` — `tsc -b && vite build` PASS with 0 errors.
4. `bash -n scripts/install-master.sh scripts/install-agent.sh scripts/update-master.sh` — exit 0.
5. 4x Linux static cross-compile (`CGO_ENABLED=0 GOOS=linux GOARCH=amd64|arm64`) for `vps-master` & `vps-agent`.
6. Local E2E + Browser Subagent verification: Light & Dark modes, 1280×800 & 1021px layouts, Card & Table views, all 4 Drawer tabs (`Tổng quan`, `Dịch vụ`, `Tiến trình`, `Cấu hình & Agent`), no `vv2.0.0`, no console/network errors.
7. Update `.memory-bank/activeContext.md`, `.memory-bank/progress.md`, `README.md` (add `update-master.sh` & v2.1 migration note), commit, push `main` + tag `v2.1.0`.
