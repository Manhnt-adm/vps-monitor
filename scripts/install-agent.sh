#!/usr/bin/env bash
set -euo pipefail

REPO="${VPSMON_REPO:-Manhnt-adm/vps-monitor}"
VERSION="${VPSMON_VERSION:-latest}"
MASTER_URL=""
TOKEN=""
INTERVAL="2s"

usage() {
  cat <<EOF
Usage: install-agent.sh --master <url> --token <token> [options]
  --master <url>         Master URL (e.g. https://monitor.example.com)
  --token <token>        One-time 64-char node token
  --interval <duration>  Metrics push interval (default: ${INTERVAL})
  --repo <owner/repo>    GitHub repository (default: ${REPO})
  --version <tag|latest> Release tag or 'latest' (default: ${VERSION})
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --master) MASTER_URL="$2"; shift 2 ;;
    --token) TOKEN="$2"; shift 2 ;;
    --interval) INTERVAL="$2"; shift 2 ;;
    --repo) REPO="$2"; shift 2 ;;
    --version) VERSION="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown argument: $1" >&2; usage; exit 1 ;;
  esac
done

if [[ -z "${MASTER_URL}" || -z "${TOKEN}" ]]; then
  echo "Error: --master and --token are required." >&2
  usage
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "${ARCH_RAW}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Error: unsupported architecture '${ARCH_RAW}'." >&2; exit 1 ;;
esac

if [[ "${VERSION}" == "latest" ]]; then
  DOWNLOAD_URL="https://github.com/${REPO}/releases/latest/download/vps-agent-linux-${ARCH}"
else
  DOWNLOAD_URL="https://github.com/${REPO}/releases/download/${VERSION}/vps-agent-linux-${ARCH}"
fi

IS_TERMUX=false
if [[ -n "${TERMUX_VERSION:-}" ]] || [[ "${PREFIX:-}" == *"com.termux"* ]] || [[ -d "/data/data/com.termux" ]]; then
  IS_TERMUX=true
fi

if [[ "${IS_TERMUX}" == "true" ]]; then
  echo "[Termux] Detected Android Termux (${ARCH})."
  BIN_DIR="${PREFIX:-/data/data/com.termux/files/usr}/bin"
  CONF_DIR="${HOME}/.config/vps-agent"
  BOOT_DIR="${HOME}/.termux/boot"
  mkdir -p "${BIN_DIR}" "${CONF_DIR}" "${BOOT_DIR}"

  echo "Downloading vps-agent from ${DOWNLOAD_URL}..."
  curl -fsSL "${DOWNLOAD_URL}" -o "${BIN_DIR}/vps-agent"
  chmod 0755 "${BIN_DIR}/vps-agent"

  cat <<EOF >"${CONF_DIR}/env"
VPSMON_MASTER=${MASTER_URL}
VPSMON_TOKEN=${TOKEN}
EOF
  chmod 0600 "${CONF_DIR}/env"

  cat <<EOF >"${HOME}/start-vps-agent.sh"
#!/data/data/com.termux/files/usr/bin/bash
set -a
source "${CONF_DIR}/env"
set +a
pkill -f "vps-agent" >/dev/null 2>&1 || true
nohup "${BIN_DIR}/vps-agent" --interval "${INTERVAL}" >"${CONF_DIR}/agent.log" 2>&1 &
echo "vps-agent started (PID \$!). Logs: ${CONF_DIR}/agent.log"
EOF
  chmod 0700 "${HOME}/start-vps-agent.sh"

  cat <<EOF >"${BOOT_DIR}/vps-agent"
#!/data/data/com.termux/files/usr/bin/bash
termux-wake-lock || true
"${HOME}/start-vps-agent.sh"
EOF
  chmod 0700 "${BOOT_DIR}/vps-agent"

  "${HOME}/start-vps-agent.sh"
  echo "Termux installation complete. Boot script saved to ${BOOT_DIR}/vps-agent."
  exit 0
fi

# Standard Linux systemd installation
if [[ "$(id -u)" -ne 0 ]]; then
  echo "Error: Linux systemd installation requires root (use sudo)." >&2
  exit 1
fi

SERVICE_USER="vps-agent"
BIN_PATH="/usr/local/bin/vps-agent"
ENV_DIR="/etc/vps-agent"
ENV_FILE="${ENV_DIR}/env"

echo "[1/4] Downloading vps-agent (linux/${ARCH}) from ${DOWNLOAD_URL}..."
TMP_BIN="$(mktemp)"
curl -fsSL "${DOWNLOAD_URL}" -o "${TMP_BIN}"
chmod 0755 "${TMP_BIN}"
mv "${TMP_BIN}" "${BIN_PATH}"
chown root:root "${BIN_PATH}"

echo "[2/4] Creating non-root system user '${SERVICE_USER}' and env file..."
if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin "${SERVICE_USER}"
fi
mkdir -p "${ENV_DIR}"
cat <<EOF >"${ENV_FILE}"
VPSMON_MASTER=${MASTER_URL}
VPSMON_TOKEN=${TOKEN}
EOF
chown -R "${SERVICE_USER}:${SERVICE_USER}" "${ENV_DIR}"
chmod 0700 "${ENV_DIR}"
chmod 0600 "${ENV_FILE}"

echo "[3/4] Installing hardened systemd unit /etc/systemd/system/vps-agent.service..."
cat <<EOF >/etc/systemd/system/vps-agent.service
[Unit]
Description=Personal VPS Monitor Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH} --interval ${INTERVAL}
Restart=always
RestartSec=3

# Hardening (read-only telemetry)
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
CapabilityBoundingSet=
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX

[Install]
WantedBy=multi-user.target
EOF

echo "[4/4] Enabling and starting vps-agent..."
systemctl daemon-reload
systemctl enable --now vps-agent
echo "vps-agent installed and running."
