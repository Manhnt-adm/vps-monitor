#!/usr/bin/env bash
set -euo pipefail

REPO="${VPSMON_REPO:-Manhnt-adm/vps-monitor}"
VERSION="${VPSMON_VERSION:-latest}"
LISTEN_ADDR="127.0.0.1:8080"
PROXY_MODE="cloudflare"
DATA_DIR="/var/lib/vps-master"
ENV_DIR="/etc/vps-master"
ENV_FILE="${ENV_DIR}/env"
BIN_PATH="/usr/local/bin/vps-master"
SERVICE_USER="vps-master"
UPGRADE=false

usage() {
  cat <<EOF
Usage: install-master.sh [options]
  --repo <owner/repo>    GitHub repository (default: ${REPO})
  --version <tag|latest> Release tag or 'latest' (default: ${VERSION})
  --listen <addr>        Listen address (default: ${LISTEN_ADDR})
  --proxy-mode <mode>    Proxy mode: cloudflare|nginx|direct (default: ${PROXY_MODE})
  --upgrade              Upgrade binary only and restart service (preserves unit and ${ENV_FILE})
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --repo) REPO="$2"; shift 2 ;;
    --version) VERSION="$2"; shift 2 ;;
    --listen) LISTEN_ADDR="$2"; shift 2 ;;
    --proxy-mode) PROXY_MODE="$2"; shift 2 ;;
    --upgrade) UPGRADE=true; shift ;;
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

BIN_NAME="vps-master-linux-${ARCH}"
if [[ "${VERSION}" == "latest" ]]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi
DOWNLOAD_URL="${BASE_URL}/${BIN_NAME}"
CHECKSUMS_URL="${BASE_URL}/checksums.txt"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

verify_sha256() {
  local file_path="$1"
  local checksums_file="$2"
  local expected_name="$3"

  local expected_hash
  expected_hash="$(awk -v name="${expected_name}" '$2 == name || $2 == ("*" name) { print $1; exit }' "${checksums_file}")"
  if [[ -z "${expected_hash}" ]]; then
    echo "Error: checksum for '${expected_name}' not found in checksums.txt." >&2
    return 1
  fi

  local actual_hash
  if command -v sha256sum >/dev/null 2>&1; then
    actual_hash="$(sha256sum "${file_path}" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual_hash="$(shasum -a 256 "${file_path}" | awk '{print $1}')"
  else
    echo "Error: neither sha256sum nor shasum is installed; cannot verify binary checksum." >&2
    return 1
  fi

  if [[ "${actual_hash}" != "${expected_hash}" ]]; then
    echo "Error: SHA-256 mismatch for ${expected_name}!" >&2
    echo "  Expected: ${expected_hash}" >&2
    echo "  Actual:   ${actual_hash}" >&2
    return 1
  fi
  echo "SHA-256 verified (${expected_name}: ${actual_hash})."
}

if [[ "${UPGRADE}" == "true" ]]; then
  echo "[1/3] Downloading vps-master (linux/${ARCH}) and checksums.txt from ${BASE_URL}..."
  curl -fsSL "${DOWNLOAD_URL}" -o "${TMP_DIR}/${BIN_NAME}"
  curl -fsSL "${CHECKSUMS_URL}" -o "${TMP_DIR}/checksums.txt"
  verify_sha256 "${TMP_DIR}/${BIN_NAME}" "${TMP_DIR}/checksums.txt" "${BIN_NAME}"
  chmod 0755 "${TMP_DIR}/${BIN_NAME}"

  echo "[2/3] Replacing binary atomically at ${BIN_PATH} (preserving unit and ${ENV_FILE})..."
  TMP_INSTALL="$(mktemp "${BIN_PATH}.XXXXXX")"
  mv -f "${TMP_DIR}/${BIN_NAME}" "${TMP_INSTALL}"
  chown root:root "${TMP_INSTALL}"
  chmod 0755 "${TMP_INSTALL}"
  mv -f "${TMP_INSTALL}" "${BIN_PATH}"

  echo "[3/3] Restarting vps-master..."
  systemctl restart vps-master
  echo "vps-master upgraded successfully."
  exit 0
fi

echo "[1/5] Downloading vps-master (linux/${ARCH}) and checksums.txt from ${BASE_URL}..."
curl -fsSL "${DOWNLOAD_URL}" -o "${TMP_DIR}/${BIN_NAME}"
curl -fsSL "${CHECKSUMS_URL}" -o "${TMP_DIR}/checksums.txt"
verify_sha256 "${TMP_DIR}/${BIN_NAME}" "${TMP_DIR}/checksums.txt" "${BIN_NAME}"
chmod 0755 "${TMP_DIR}/${BIN_NAME}"

echo "[2/5] Creating non-root system user '${SERVICE_USER}', data dir, and ${ENV_FILE}..."
if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin "${SERVICE_USER}"
fi
mkdir -p "${DATA_DIR}" "${ENV_DIR}"
chown "${SERVICE_USER}:${SERVICE_USER}" "${DATA_DIR}"
chmod 0750 "${DATA_DIR}"

{
  printf 'LISTEN_ADDR=%s\n' "${LISTEN_ADDR}"
  printf 'PROXY_MODE=%s\n' "${PROXY_MODE}"
} >"${ENV_FILE}"
chown -R "${SERVICE_USER}:${SERVICE_USER}" "${ENV_DIR}"
chmod 0700 "${ENV_DIR}"
chmod 0600 "${ENV_FILE}"

echo "[3/5] Installing binary atomically to ${BIN_PATH}..."
TMP_INSTALL="$(mktemp "${BIN_PATH}.XXXXXX")"
mv -f "${TMP_DIR}/${BIN_NAME}" "${TMP_INSTALL}"
chown root:root "${TMP_INSTALL}"
chmod 0755 "${TMP_INSTALL}"
mv -f "${TMP_INSTALL}" "${BIN_PATH}"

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
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH} --listen \${LISTEN_ADDR} --db ${DATA_DIR}/vps-monitor.db --proxy-mode \${PROXY_MODE}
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

echo "[5/5] Enabling and restarting vps-master..."
systemctl daemon-reload
systemctl enable vps-master
systemctl restart vps-master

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
