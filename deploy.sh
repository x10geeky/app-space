#!/usr/bin/env bash
# Interactive remote build + install/update script for App Space on UGREEN NAS (UGOS Pro).
# Builds directly on the NAS Docker engine (no Docker Desktop required on your Mac).
# Usage: ./deploy.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
IMAGE="ugos-community/appstore:0.1.0"
SRC_TAR="/tmp/app-space-src.tar.gz"
COMPOSE_SRC="${ROOT}/ugos_docker/com.ugos.community.appstore/rootfs_common/docker-compose.yaml"
REMOTE_DIR="/volume1/docker/app-space"

echo "=== App Space — Deploy / Update to UGREEN NAS ==="
ENV_FILE="${ROOT}/.env"
if [[ -f "${ENV_FILE}" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "${ENV_FILE}"
  set +a
fi

if [[ -z "${NAS_HOST:-}" ]]; then
  read -rp "NAS IP / Hostname: " NAS_HOST
else
  echo "Using NAS_HOST from .env: ${NAS_HOST}"
fi

if [[ -z "${NAS_USER:-}" ]]; then
  read -rp "SSH Username: " NAS_USER
else
  echo "Using NAS_USER from .env: ${NAS_USER}"
fi

if [[ -z "${NAS_PASS:-}" && "${NAS_USE_SSH_KEY:-0}" != "1" ]]; then
  read -rsp "SSH Password (leave empty to use SSH key): " NAS_PASS
  echo
elif [[ -n "${NAS_PASS:-}" ]]; then
  echo "Using NAS_PASS from .env"
fi

if [[ -z "${NAS_HOST}" || -z "${NAS_USER}" ]]; then
  echo "Error: NAS IP and SSH Username are required." >&2
  exit 1
fi

echo
echo "==> [1/3] Packaging source code (building on NAS, no local Docker needed)..."
rm -f "${SRC_TAR}"
COPYFILE_DISABLE=1 tar -czf "${SRC_TAR}" \
  --exclude='node_modules' \
  --exclude='dist' \
  --exclude='.git' \
  --exclude='.env' \
  --exclude='*.upk' \
  --exclude='*.tar' \
  --exclude='ugos_docker/*/build_dir' \
  --exclude='ugos_docker/*/rootfs_*/images' \
  -C "${ROOT}" \
  Dockerfile .dockerignore backend frontend

run_scp() {
  local src="$1"
  local dst="$2"
  if [[ -z "${NAS_PASS}" ]]; then
    ssh -o StrictHostKeyChecking=accept-new "${NAS_USER}@${NAS_HOST}" "cat > '${dst}'" < "${src}"
  else
    NAS_PASS_ENV="${NAS_PASS}" expect -c "
      set timeout -1
      spawn sh -c {ssh -o StrictHostKeyChecking=accept-new \"${NAS_USER}@${NAS_HOST}\" \"cat > '${dst}'\" < \"${src}\"}
      expect {
        \"*assword:*\" { send \"\$env(NAS_PASS_ENV)\r\"; exp_continue }
        eof
      }
      lassign [wait] pid spawnid os_error value
      exit \$value
    "
  fi
}

run_ssh() {
  local cmd="$1"
  if [[ -z "${NAS_PASS}" ]]; then
    ssh -t -o StrictHostKeyChecking=accept-new "${NAS_USER}@${NAS_HOST}" "${cmd}"
  else
    NAS_PASS_ENV="${NAS_PASS}" expect -c "
      set timeout -1
      spawn ssh -o StrictHostKeyChecking=accept-new \"${NAS_USER}@${NAS_HOST}\" \"$cmd\"
      expect {
        \"*assword:*\" { send \"\$env(NAS_PASS_ENV)\r\"; exp_continue }
        eof
      }
      lassign [wait] pid spawnid os_error value
      exit \$value
    "
  fi
}

echo "==> [2/3] Uploading source & compose file to ${NAS_HOST}..."
run_scp "${SRC_TAR}" "/tmp/app-space-src.tar.gz"
run_scp "${COMPOSE_SRC}" "/tmp/app-space-docker-compose.yaml"
rm -f "${SRC_TAR}"

echo "==> [3/3] Building image and starting/updating App Space on ${NAS_HOST}..."
SUDO_PREFIX="sudo"
if [[ -n "${NAS_PASS}" ]]; then
  PASS_B64="$(printf '%s' "${NAS_PASS}" | base64)"
  REMOTE_SCRIPT=$(cat <<EOF
set -e
PASS=\$(printf '%s' '${PASS_B64}' | base64 -d)
run_sudo() { printf '%s\n' "\$PASS" | sudo -S "\$@"; }
rm -rf /tmp/app-space-deploy && mkdir -p /tmp/app-space-deploy/src
tar -xzf /tmp/app-space-src.tar.gz -C /tmp/app-space-deploy/src
run_sudo mkdir -p "${REMOTE_DIR}" /volume1/docker/ugos-community-store
run_sudo docker build -t "${IMAGE}" /tmp/app-space-deploy/src
EXISTING_CFG=\$(run_sudo docker inspect -f '{{index .Config.Labels "com.docker.compose.project.config_files"}}' ugos-community-appstore 2>/dev/null || true)
if [ -n "\$EXISTING_CFG" ] && [ -f "\$EXISTING_CFG" ]; then
  echo "Updating existing App Space project (\$EXISTING_CFG)..."
  run_sudo docker compose -f "\$EXISTING_CFG" up -d --force-recreate
else
  echo "Deploying App Space in ${REMOTE_DIR}..."
  run_sudo cp /tmp/app-space-docker-compose.yaml "${REMOTE_DIR}/docker-compose.yaml"
  run_sudo docker rm -f ugos-community-appstore 2>/dev/null || true
  run_sudo docker compose -f "${REMOTE_DIR}/docker-compose.yaml" up -d --force-recreate
fi
rm -rf /tmp/app-space-deploy /tmp/app-space-src.tar.gz /tmp/app-space-docker-compose.yaml
EOF
)
else
  REMOTE_SCRIPT=$(cat <<EOF
set -e
rm -rf /tmp/app-space-deploy && mkdir -p /tmp/app-space-deploy/src
tar -xzf /tmp/app-space-src.tar.gz -C /tmp/app-space-deploy/src
${SUDO_PREFIX} mkdir -p "${REMOTE_DIR}" /volume1/docker/ugos-community-store
${SUDO_PREFIX} docker build -t "${IMAGE}" /tmp/app-space-deploy/src
EXISTING_CFG=\$(${SUDO_PREFIX} docker inspect -f '{{index .Config.Labels "com.docker.compose.project.config_files"}}' ugos-community-appstore 2>/dev/null || true)
if [ -n "\$EXISTING_CFG" ] && [ -f "\$EXISTING_CFG" ]; then
  echo "Updating existing App Space project (\$EXISTING_CFG)..."
  ${SUDO_PREFIX} docker compose -f "\$EXISTING_CFG" up -d --force-recreate
else
  echo "Deploying App Space in ${REMOTE_DIR}..."
  ${SUDO_PREFIX} cp /tmp/app-space-docker-compose.yaml "${REMOTE_DIR}/docker-compose.yaml"
  ${SUDO_PREFIX} docker rm -f ugos-community-appstore 2>/dev/null || true
  ${SUDO_PREFIX} docker compose -f "${REMOTE_DIR}/docker-compose.yaml" up -d --force-recreate
fi
rm -rf /tmp/app-space-deploy /tmp/app-space-src.tar.gz /tmp/app-space-docker-compose.yaml
EOF
)
fi

SCRIPT_B64="$(printf '%s' "${REMOTE_SCRIPT}" | base64 | tr -d '\n')"
run_ssh "printf '%s' '${SCRIPT_B64}' | base64 -d | sh"

echo
echo "Done! App Space is running at: http://${NAS_HOST}:8090"
