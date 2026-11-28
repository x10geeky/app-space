#!/usr/bin/env bash
# Build the UGOS Community App Store as a UGOS Pro *Docker app* (.upk)
#
#   ./build.sh            -> dist/<arch>_nasync_com.ugos.community.appstore_<ver>.<build>.upk
#   BUILD=2 ./build.sh    -> custom build number
#
# Requirements on the build host: Docker (with buildx), and tools/ugcli.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
APP_ID="com.ugos.community.appstore"
VERSION="0.1.0"
BUILD="${BUILD:-1}"
ARCH="amd64"
IMAGE="ugos-community/appstore:${VERSION}"
PROJ="${ROOT}/ugos_docker/${APP_ID}"
UGCLI="${ROOT}/tools/ugcli"

echo "==> [1/4] Building image ${IMAGE} (linux/${ARCH})"
# No provenance/SBOM attestations: keeps `docker save` output a plain single-platform image
# that older Docker Engines on the NAS can `docker load`.
docker buildx build --platform "linux/${ARCH}" --provenance=false --sbom=false \
  -t "${IMAGE}" --load "${ROOT}"

echo "==> [2/4] Exporting image tar"
mkdir -p "${PROJ}/rootfs_${ARCH}/images"
rm -f "${PROJ}/rootfs_${ARCH}/images/"*.tar
docker save "${IMAGE}" -o "${PROJ}/rootfs_${ARCH}/images/ugos-appstore.tar"

echo "==> [3/4] Validating UGOS project"
( cd "${PROJ}" && "${UGCLI}" check )

echo "==> [4/4] Packing .upk"
rm -rf "${PROJ}/build_dir"
( cd "${PROJ}" && "${UGCLI}" pack --build "${BUILD}" --arch "${ARCH}" --product-series nasync )

mkdir -p "${ROOT}/dist"
find "${PROJ}/build_dir" -name '*.upk' -exec cp {} "${ROOT}/dist/" \;
echo
echo "Done. Packages in ${ROOT}/dist:"
ls -lh "${ROOT}/dist/"*.upk
