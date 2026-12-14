#!/usr/bin/env bash
set -euo pipefail

REPO="${VPSMON_REPO:-Manhnt-adm/vps-monitor}"
VERSION="${VPSMON_VERSION:-latest}"
LISTEN_ADDR="127.0.0.1:8080"
DATA_DIR="/var/lib/vps-master"
BIN_PATH="/usr/local/bin/vps-master"
SERVICE_USER="vps-master"

usage() {
  cat <<EOF
Usage: install-master.sh [options]
  --repo <owner/repo>    GitHub repository (default: ${REPO})
  --version <tag|latest> Release tag or 'latest' (default: ${VERSION})
  --listen <addr>        Listen address (default: ${LISTEN_ADDR})
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --repo) REPO="$2"; shift 2 ;;
    --version) VERSION="$2"; shift 2 ;;
    --listen) LISTEN_ADDR="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown argument: $1" >&2; usage; exit 1 ;;
  esac
done

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Error: install-master.sh must be run as root (use sudo)." >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "${ARCH_RAW}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Error: unsupported architecture '${ARCH_RAW}'." >&2; exit 1 ;;
esac

if [[ "${VERSION}" == "latest" ]]; then
  DOWNLOAD_URL="https://github.com/${REPO}/releases/latest/download/vps-master-linux-${ARCH}"
else
  DOWNLOAD_URL="https://github.com/${REPO}/releases/download/${VERSION}/vps-master-linux-${ARCH}"
fi

echo "[1/5] Downloading vps-master (linux/${ARCH}) from ${DOWNLOAD_URL}..."
TMP_BIN="$(mktemp)"
curl -fsSL "${DOWNLOAD_URL}" -o "${TMP_BIN}"
chmod 0755 "${TMP_BIN}"

echo "[2/5] Creating non-root system user '${SERVICE_USER}' and data directory..."
if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin "${SERVICE_USER}"
fi
mkdir -p "${DATA_DIR}"
chown "${SERVICE_USER}:${SERVICE_USER}" "${DATA_DIR}"
chmod 0750 "${DATA_DIR}"

echo "[3/5] Installing binary to ${BIN_PATH}..."
mv "${TMP_BIN}" "${BIN_PATH}"
chown root:root "${BIN_PATH}"
chmod 0755 "${BIN_PATH}"

echo "[4/5] Installing hardened systemd unit /etc/systemd/system/vps-master.service..."
cat <<EOF >/etc/systemd/system/vps-master.service
[Unit]
Description=Personal VPS Monitor Master
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
Environment=TRUST_PROXY=true
ExecStart=${BIN_PATH} --listen ${LISTEN_ADDR} --db ${DATA_DIR}/vps-monitor.db --trust-proxy
Restart=on-failure
RestartSec=3

# Hardening
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=${DATA_DIR}
CapabilityBoundingSet=
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX

[Install]
WantedBy=multi-user.target
EOF

echo "[5/5] Enabling and starting vps-master..."
systemctl daemon-reload
systemctl enable --now vps-master

cat <<EOF

========================================================================
vps-master is installed and listening on http://${LISTEN_ADDR}
========================================================================

1. Retrieve your initial generated admin password (first boot only):
   sudo journalctl -u vps-master -n 50 --no-pager

2. Expose securely via Cloudflare Tunnel (zero public ports required):
   # Install cloudflared, then authenticate & create a tunnel:
   cloudflared tunnel login
   cloudflared tunnel create vps-monitor
   cloudflared tunnel route dns vps-monitor monitor.yourdomain.com

   # /etc/cloudflared/config.yml:
   tunnel: <TUNNEL_UUID>
   credentials-file: /root/.cloudflared/<TUNNEL_UUID>.json
   ingress:
     - hostname: monitor.yourdomain.com
       service: http://${LISTEN_ADDR}
     - service: http_status:404

   sudo cloudflared service install
   sudo systemctl enable --now cloudflared
========================================================================
EOF
