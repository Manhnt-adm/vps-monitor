#!/usr/bin/env bash
set -euo pipefail

# One-command upgrade for Personal VPS Monitor Master:
#   curl -fsSL https://raw.githubusercontent.com/Manhnt-adm/vps-monitor/main/scripts/update-master.sh | sudo bash

REPO="${VPSMON_REPO:-Manhnt-adm/vps-monitor}"
VERSION="${VPSMON_VERSION:-latest}"
BIN_PATH="/usr/local/bin/vps-master"

usage() {
  cat <<EOF
Usage: update-master.sh [options]
  --repo <owner/repo>    GitHub repository (default: ${REPO})
  --version <tag|latest> Release tag or 'latest' (default: ${VERSION})
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --repo) REPO="$2"; shift 2 ;;
    --version) VERSION="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown argument: $1" >&2; usage; exit 1 ;;
  esac
done

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Error: update-master.sh must be run as root (use sudo)." >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "${ARCH_RAW}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Error: unsupported architecture '${ARCH_RAW}'." >&2; exit 1 ;;
esac

OLD_VERSION="not-installed"
if [[ -x "${BIN_PATH}" ]]; then
  OLD_VERSION="$("${BIN_PATH}" --version 2>/dev/null | head -n1 || true)"
  if [[ -z "${OLD_VERSION}" ]]; then
    OLD_VERSION="unknown"
  fi
fi

if [[ "${VERSION}" == "latest" ]]; then
  RESOLVED_URL="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" || true)"
  RESOLVED_TAG="${RESOLVED_URL##*/}"
  if [[ -n "${RESOLVED_TAG}" && "${RESOLVED_TAG}" != "latest" ]]; then
    VERSION="${RESOLVED_TAG}"
  fi
fi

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

echo "[1/3] Downloading vps-master (${VERSION}, linux/${ARCH}) and checksums.txt..."
curl -fsSL "${DOWNLOAD_URL}" -o "${TMP_DIR}/${BIN_NAME}"
curl -fsSL "${CHECKSUMS_URL}" -o "${TMP_DIR}/checksums.txt"
verify_sha256 "${TMP_DIR}/${BIN_NAME}" "${TMP_DIR}/checksums.txt" "${BIN_NAME}"

echo "[2/3] Swapping ${BIN_PATH} atomically..."
TMP_INSTALL="$(mktemp "${BIN_PATH}.XXXXXX")"
mv -f "${TMP_DIR}/${BIN_NAME}" "${TMP_INSTALL}"
chown root:root "${TMP_INSTALL}"
chmod 0755 "${TMP_INSTALL}"
mv -f "${TMP_INSTALL}" "${BIN_PATH}"

NEW_VERSION="$("${BIN_PATH}" --version 2>/dev/null | head -n1 || true)"
if [[ -z "${NEW_VERSION}" ]]; then
  NEW_VERSION="${VERSION}"
fi

echo "[3/3] Restarting vps-master service..."
if command -v systemctl >/dev/null 2>&1; then
  systemctl restart vps-master
fi

echo "Updated vps-master: ${OLD_VERSION} -> ${NEW_VERSION}"
