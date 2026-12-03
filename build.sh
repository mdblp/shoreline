#!/bin/sh -e

rm -rf dist
mkdir dist
export GO111MODULE=on

TARGETPLATFORM=$1
if [ "$TARGETPLATFORM" = "linux/arm64" ]; then
    export GOOS=linux
    export GOARCH=arm64
else
    # Default to linux/amd64 regardless of the build machine OS (e.g. macOS)
    export GOOS=linux
    export GOARCH=amd64
fi
export CGO_ENABLED=0

# generate version number
if [ -n "${APP_VERSION:-}" ]; then
    VERSION_BASE=${APP_VERSION}
else
    VERSION_BASE=$(git describe --abbrev=0 --tags 2> /dev/null || echo 'dblp.0.0.0')
fi
VERSION_SHORT_COMMIT=$(git rev-parse --short HEAD)
VERSION_FULL_COMMIT=$(git rev-parse HEAD)

GO_COMMON_PATH="github.com/mdblp/go-common/v2"

echo "go vet check"
go vet ./...

echo "Build shoreline $VERSION_BASE+$VERSION_FULL_COMMIT"
go mod tidy
go build -ldflags "-X $GO_COMMON_PATH/clients/version.ReleaseNumber=$VERSION_BASE \
    -X $GO_COMMON_PATH/clients/version.FullCommit=$VERSION_FULL_COMMIT \
    -X $GO_COMMON_PATH/clients/version.ShortCommit=$VERSION_SHORT_COMMIT" \
    -o dist/shoreline shoreline.go
