#!/usr/bin/env bash
# web-server.sh builds the server and starts it with a new, empty database for the web tests.
set -eu -o pipefail

dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
serverPath="$dir/../../pkg/server"
port="${PORT:-3002}"
tmpDir=$(mktemp -d)

(cd "$serverPath/assets" && ./styles/build.sh && ./js/build.sh)

moduleName="github.com/dnote/dnote"
ldflags="-X '$moduleName/pkg/server/buildinfo.CSSFiles=main.css' -X '$moduleName/pkg/server/buildinfo.JSFiles=main.js' -X '$moduleName/pkg/server/buildinfo.Version=test' -X '$moduleName/pkg/server/buildinfo.Standalone=true'"
(cd "$serverPath" && go build -ldflags "$ldflags" -tags fts5 -o "$tmpDir/dnote-server" .)

LOG_LEVEL=error exec "$tmpDir/dnote-server" start \
  --port "$port" \
  --baseUrl "http://localhost:$port" \
  --dbPath "$tmpDir/server.db"
