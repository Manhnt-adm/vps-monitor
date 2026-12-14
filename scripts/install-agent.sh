#!/usr/bin/env bash
set -euo pipefail

REPO="${VPSMON_REPO:-Manhnt-adm/vps-monitor}"
VERSION="${VPSMON_VERSION:-latest}"
MASTER_URL=""
TOKEN=""
INTERVAL="2s"
DISK_PATH=""

usage() {
  cat <<EOF
Usage: install-agent.sh --master <url> --token <token> [options]
  --master <url>         Master URL (e.g. https://monitor.example.com)
  --token <token>        One-time 64-char node token
  --interval <duration>  Metrics push interval (default: ${INTERVAL})
  --disk-path <path>     Filesystem path for disk monitoring (env: VPSMON_DISK_PATH)
  --repo <owner/repo>    GitHub repository (default: ${REPO})
  --version <tag|latest> Release tag or 'latest' (default: ${VERSION})
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --master) MASTER_URL="$2"; shift 2 ;;
    --token) TOKEN="$2"; shift 2 ;;
    --interval) INTERVAL="$2"; shift 2 ;;
    --disk-path) DISK_PATH="$2"; shift 2 ;;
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

IS_TERMUX=false
if [[ -n "${TERMUX_VERSION:-}" ]] || [[ "${PREFIX:-}" == *"com.termux"* ]] || [[ -d "/data/data/com.termux" ]]; then
  IS_TERMUX=true
fi

if [[ "${IS_TERMUX}" != "true" && "$(id -u)" -ne 0 ]]; then
  echo "Error: Linux systemd installation requires root (use sudo)." >&2
  exit 1
fi

BIN_NAME="vps-agent-linux-${ARCH}"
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

echo "Downloading vps-agent (linux/${ARCH}) and checksums.txt from ${BASE_URL}..."
curl -fsSL "${DOWNLOAD_URL}" -o "${TMP_DIR}/${BIN_NAME}"
curl -fsSL "${CHECKSUMS_URL}" -o "${TMP_DIR}/checksums.txt"
verify_sha256 "${TMP_DIR}/${BIN_NAME}" "${TMP_DIR}/checksums.txt" "${BIN_NAME}"

if [[ "${IS_TERMUX}" == "true" ]]; then
  echo "[Termux] Detected Android Termux (${ARCH})."
  BIN_DIR="${PREFIX:-/data/data/com.termux/files/usr}/bin"
  CONF_DIR="${HOME}/.config/vps-agent"
  BOOT_DIR="${HOME}/.termux/boot"
  mkdir -p "${BIN_DIR}" "${CONF_DIR}" "${BOOT_DIR}"

  TMP_INSTALL="$(mktemp "${BIN_DIR}/.vps-agent.XXXXXX")"
  mv -f "${TMP_DIR}/${BIN_NAME}" "${TMP_INSTALL}"
  chmod 0755 "${TMP_INSTALL}"
  mv -f "${TMP_INSTALL}" "${BIN_DIR}/vps-agent"

  {
    printf 'VPSMON_MASTER=%q\n' "${MASTER_URL}"
    printf 'VPSMON_TOKEN=%q\n' "${TOKEN}"
    if [[ -n "${DISK_PATH}" ]]; then
      printf 'VPSMON_DISK_PATH=%q\n' "${DISK_PATH}"
    fi
  } >"${CONF_DIR}/env"
  chmod 0600 "${CONF_DIR}/env"

  cat <<EOF >"${HOME}/start-vps-agent.sh"
#!/data/data/com.termux/files/usr/bin/bash
set -euo pipefail
set -a
source "${CONF_DIR}/env"
set +a

PID_FILE="${CONF_DIR}/agent.pid"
if [[ -f "\${PID_FILE}" ]]; then
  OLD_PID="\$(cat "\${PID_FILE}" 2>/dev/null || true)"
  if [[ -n "\${OLD_PID}" && "\${OLD_PID}" =~ ^[0-9]+$ ]] && kill -0 "\${OLD_PID}" 2>/dev/null; then
    kill "\${OLD_PID}" 2>/dev/null || true
    for _ in 1 2 3 4 5; do
      if ! kill -0 "\${OLD_PID}" 2>/dev/null; then
        break
      fi
      sleep 1
    done
    if kill -0 "\${OLD_PID}" 2>/dev/null; then
      kill -9 "\${OLD_PID}" 2>/dev/null || true
    fi
  fi
  rm -f "\${PID_FILE}"
fi

nohup "${BIN_DIR}/vps-agent" --interval "${INTERVAL}" >"${CONF_DIR}/agent.log" 2>&1 &
NEW_PID=\$!
echo "\${NEW_PID}" >"\${PID_FILE}"
echo "vps-agent started (PID \${NEW_PID}). Logs: ${CONF_DIR}/agent.log"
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
SERVICE_USER="vps-agent"
BASE_DIR="/var/lib/vps-agent"
BIN_DIR="${BASE_DIR}/bin"
BIN_PATH="${BIN_DIR}/vps-agent"
LEGACY_BIN_PATH="/usr/local/bin/vps-agent"
ENV_DIR="/etc/vps-agent"
ENV_FILE="${ENV_DIR}/env"

echo "[1/4] Creating non-root system user '${SERVICE_USER}' and directories..."
if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin "${SERVICE_USER}"
fi
mkdir -p "${BIN_DIR}" "${ENV_DIR}"
chown "${SERVICE_USER}:${SERVICE_USER}" "${BASE_DIR}" "${BIN_DIR}"
chmod 0750 "${BASE_DIR}" "${BIN_DIR}"

echo "[2/4] Installing vps-agent (linux/${ARCH}) atomically to ${BIN_PATH}..."
TMP_INSTALL="$(mktemp "${BIN_PATH}.XXXXXX")"
mv -f "${TMP_DIR}/${BIN_NAME}" "${TMP_INSTALL}"
chown "${SERVICE_USER}:${SERVICE_USER}" "${TMP_INSTALL}"
chmod 0755 "${TMP_INSTALL}"
mv -f "${TMP_INSTALL}" "${BIN_PATH}"

if [[ -f "${LEGACY_BIN_PATH}" ]]; then
  echo "Removing legacy v2.0.0 binary at ${LEGACY_BIN_PATH}..."
  rm -f "${LEGACY_BIN_PATH}"
fi

{
  printf 'VPSMON_MASTER=%s\n' "${MASTER_URL}"
  printf 'VPSMON_TOKEN=%s\n' "${TOKEN}"
  if [[ -n "${DISK_PATH}" ]]; then
    printf 'VPSMON_DISK_PATH=%s\n' "${DISK_PATH}"
  fi
} >"${ENV_FILE}"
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

# Hardening (read-only telemetry + self-update dir)
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=${BASE_DIR}
CapabilityBoundingSet=
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX

[Install]
WantedBy=multi-user.target
EOF

echo "[4/4] Enabling and restarting vps-agent..."
systemctl daemon-reload
systemctl enable vps-agent
systemctl restart vps-agent
echo "vps-agent installed and running."
