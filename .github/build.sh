#!/usr/bin/env bash
# Cross-compiles the release binaries into dist/. Usage: build.sh <version>
set -euo pipefail
version="${1:?version}"
rm -rf dist && mkdir -p dist
# Windows resources (icon, manifest, version info) stamped with this version.
(cd cmd/gta-radio-ripper && go run github.com/tc-hib/go-winres@v0.3.3 make \
  --arch amd64,arm64 --product-version "${version%%[-+]*}" --file-version "${version%%[-+]*}")
build() {
  echo "building $3"
  GOOS="$1" GOARCH="$2" CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X main.version=${version}" -o "dist/$3" ./cmd/gta-radio-ripper
}
build windows amd64 gta-radio-ripper.exe
build darwin  arm64 gta-radio-ripper-macos-arm64
build darwin  amd64 gta-radio-ripper-macos-amd64
build linux   amd64 gta-radio-ripper-linux-amd64
build linux   arm64 gta-radio-ripper-linux-arm64
(cd dist && sha256sum -- * > SHA256SUMS.txt)
