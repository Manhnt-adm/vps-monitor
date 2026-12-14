# Personal VPS Monitor (`v2.1.0`)

Hệ thống giám sát VPS cá nhân gọn nhẹ (tự host), tối ưu cho **VPS 1 Core / 1 GB RAM** và **Android Termux**, hoạt động an toàn sau **Cloudflare Tunnel** (không cần mở port 80/443, không cần lưu SSH key của VPS con trên Master).

- **Master (`vps-master`):** 1 file binary Go tĩnh (~11 MB, tốn ~15–25 MB RAM), nhúng sẵn giao diện React/Vite tiếng Việt (Card Grid + Bảng, chuyển đổi Sáng/Tối) và SQLite thuần Go (`modernc.org/sqlite`, WAL mode, tự dọn lịch sử >7 ngày).
- **Agent (`vps-agent`):** 1 file binary Go tĩnh (~6 MB, `CGO_ENABLED=0`, tốn ~8–15 MB RAM), đọc `/proc` thuần Go (chỉ đọc telemetry 1 chiều, hỗ trợ cả Linux VPS `amd64`/`arm64` và Android Termux), tự đo độ trễ WebSocket (`ms`) và tự động reconnect.
- **Tính năng `v2.1.0`:**
  - Giám sát realtime CPU (kèm IOWait%), RAM, Swap, Ổ đĩa (kèm Disk I/O Đọc/Ghi), Tải 1/5/15p, Băng thông mạng, Uptime & Uptime 24h%, Độ trễ `ms`, Biểu đồ lịch sử `1h / 24h / 7d`.
  - **Giám sát Dịch vụ & Tiến trình (Read-Only):** Xem trực tiếp Top 20 tiến trình CPU/RAM (`/proc`, tự động che bí mật `--token`, `PASSWORD=`, URL auth ngay tại Agent), trạng thái `systemd` (`running`/`failed`), và tự nhận diện Docker container (tùy chọn). Dữ liệu giữ hoàn toàn trong RAM Hub (0 ghi SQLite).
  - **Tự động cập nhật Agent 1 chạm (Zero-Trust):** Cập nhật Master bằng 1 lệnh (`update-master.sh`) → Dashboard tự báo các Agent lệch phiên bản → Bấm **Cập nhật Agent** (từng máy hoặc tất cả). Master chỉ gửi mã phiên bản `vX.Y.Z`, Agent tự tải từ GitHub Releases cố định, xác thực SHA-256 `checksums.txt`, kiểm tra `--version`, hoán đổi atomic trong `/var/lib/vps-agent/bin`, tự khởi động lại bằng `syscall.Exec` (hỗ trợ cả Linux systemd và Android Termux) và tự rollback nếu bản mới crash.
  - **Giao diện cao cấp (Sáng/Tối):** Bộ icon `lucide-react`, bộ lọc nhanh & nhóm theo khu vực/nhà cung cấp, bảng có sắp xếp, Drawer chi tiết 4 tab (`Tổng quan & Biểu đồ / Dịch vụ / Tiến trình / Cấu hình & Agent`), Toast cảnh báo realtime, phím tắt (`/`, `Esc`, `R`, `G`, `T`).
  - Cảnh báo ngưỡng duy trì (Offline, CPU/RAM/Disk/Swap, sắp hết hạn VPS kể cả khi offline) gửi qua **Telegram Bot** bằng hàng đợi bất đồng bộ (async queue).
  - Quản lý chi phí & ngày gia hạn VPS, tổng hợp chi phí hàng tháng.
  - Bảo mật chuyên sâu: Session revocation, giới hạn brute-force theo `CF-Connecting-IP`, xác minh bắt buộc SHA-256 `checksums.txt`, chạy bằng user non-root (`ProtectSystem=strict`, `NoNewPrivileges=true`).

---

## 1. Cài đặt Master Server (VPS 1 Core / 1 GB RAM)

Chạy lệnh sau trên VPS Master (Debian/Ubuntu/Linux `amd64` hoặc `arm64`):

```bash
curl -fsSL https://raw.githubusercontent.com/Manhnt-adm/vps-monitor/main/scripts/install-master.sh | sudo bash
```

Script sẽ tự động:
1. Tải `vps-master-linux-<arch>` và `checksums.txt` từ GitHub Releases mới nhất, kiểm tra khớp **SHA-256** trước khi cài.
2. Tạo user không quyền root `vps-master` và thư mục dữ liệu `/var/lib/vps-master`.
3. Cài đặt và khởi chạy dịch vụ `systemd` lắng nghe **nội bộ tại `127.0.0.1:8080`** với `--proxy-mode cloudflare`.

### Lấy mật khẩu Admin lần đầu
Ở lần khởi chạy đầu tiên (khi chưa có DB), `vps-master` tự sinh mật khẩu ngẫu nhiên 20 ký tự và in ra log:

```bash
sudo journalctl -u vps-master -n 50 --no-pager
```

*(Sau khi đăng nhập Dashboard, mở **Cài đặt → Bảo mật** để đổi sang mật khẩu riêng của bạn — hệ thống sẽ tự thu hồi toàn bộ phiên đăng nhập cũ).*

### Kiểm tra trạng thái Master
```bash
sudo systemctl status vps-master
curl -fsS http://127.0.0.1:8080/api/health
# Kết quả mong đợi: {"status":"ok"}
```

---

## 2. Gắn Domain qua Cloudflare Tunnel (Khuyến nghị — Không mở port 80/443)

1. Trên **Cloudflare Dashboard → Zero Trust → Networks → Tunnels → Create a tunnel → Cloudflared**:
   - Đặt tên tunnel (ví dụ `vps-monitor`).
   - Copy dòng lệnh cài `cloudflared` (kèm token) mà Cloudflare cấp và chạy trên VPS Master.
2. Tại tab **Public Hostname → Add a public hostname**:
   - **Subdomain + Domain:** ví dụ `status.yourdomain.com`
   - **Service Type:** `HTTP`
   - **URL:** `127.0.0.1:8080`
3. Lưu cấu hình và truy cập `https://status.yourdomain.com`.

> **Lưu ý nếu bật thêm Cloudflare Access (OTP Email):**
> Hãy tạo thêm 1 rule **Bypass** riêng cho đường dẫn `status.yourdomain.com/api/agent/ws` để các VPS con kết nối WebSocket bằng `Bearer token` không bị chặn bởi trang đăng nhập Cloudflare Access.

---

## 3. Thêm VPS con / Android Termux (`vps-agent`)

1. Đăng nhập vào Dashboard tại `https://status.yourdomain.com`.
2. Bấm **`+ Thêm máy`**, nhập tên máy, khu vực, màu thẻ và thông tin gia hạn (tùy chọn).
3. Copy dòng lệnh cài đặt hiển thị **1 lần duy nhất** trên màn hình và chạy trên VPS con:

```bash
curl -fsSL https://raw.githubusercontent.com/Manhnt-adm/vps-monitor/main/scripts/install-agent.sh | sudo bash -s -- \
  --master https://status.yourdomain.com \
  --token <AGENT_TOKEN_64_HEX>
```

- **Trên Android Termux:** Chạy lệnh trên **không cần `sudo`** (`... | bash -s -- --master ... --token ...`). Script tự nhận diện Termux, lưu cấu hình an toàn tại `~/.vps-agent/`, dùng PID file để quản lý tiến trình và tự động đọc dung lượng ổ đĩa tại `$PREFIX` / `/data`.
- **Tùy chọn chọn phân vùng đĩa cần đo:** Thêm `--disk-path /data` (hoặc phân vùng khác) nếu cần.

---

## 4. Nâng cấp & Gỡ cài đặt

- **Nâng cấp Master lên bản mới nhất (1 lệnh — giữ nguyên toàn bộ DB & cấu hình `/etc/vps-master/env`):**
  ```bash
  curl -fsSL https://raw.githubusercontent.com/Manhnt-adm/vps-monitor/main/scripts/update-master.sh | sudo bash
  ```
- **Nâng cấp Agent:**
  - **Từ `v2.1.0` trở đi:** Chỉ cần bấm nút **Cập nhật Agent** (hoặc **Cập nhật tất cả**) ngay trên Web Dashboard.
  - **Lưu ý riêng khi lên từ `v2.0.0` → `v2.1.0` (chỉ làm 1 lần duy nhất):** Bản `v2.0.0` đặt binary tại `/usr/local/bin/vps-agent` bị khóa ghi bởi `ProtectSystem=strict`. Hãy chạy lại lệnh `install-agent.sh` 1 lần trên các VPS cũ để chuyển binary sang `/var/lib/vps-agent/bin/vps-agent`; từ đó về sau mọi bản cập nhật đều bấm 1 chạm trên Web.
- **Gỡ Master:**
  ```bash
  sudo systemctl disable --now vps-master
  sudo rm -f /etc/systemd/system/vps-master.service /usr/local/bin/vps-master /etc/vps-master/env
  sudo systemctl daemon-reload
  # Tùy chọn xóa dữ liệu DB: sudo rm -rf /var/lib/vps-master
  ```
- **Gỡ Agent (Linux systemd):**
  ```bash
  sudo systemctl disable --now vps-agent
  sudo rm -rf /etc/systemd/system/vps-agent.service /var/lib/vps-agent /usr/local/bin/vps-agent /etc/vps-agent/env
  sudo systemctl daemon-reload
  ```

---

## 5. Phát triển & Build từ mã nguồn

Yêu cầu: Go `1.24+` và Node.js `20+`.

```bash
# Build giao diện React nhúng vào cmd/master/dist
cd web && npm ci && npm run build && cd ..

# Chạy toàn bộ unit & integration tests
go test -count=1 ./...

# Chạy thử local (HTTP localhost)
ADMIN_PASSWORD="MyLocalPassword123!" go run ./cmd/master --insecure-dev --listen 127.0.0.1:8080
```
