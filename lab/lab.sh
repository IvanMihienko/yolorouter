#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
state=$root/.scratch/lab
compose() { docker compose -p yolorouter-lab -f lab/compose.yml "$@"; }
prepare() { node lab/prepare.mjs; }
case "${1:-}" in
  install)
    npm ci --prefix frontend --no-audit --no-fund
    npm ci --prefix lab --no-audit --no-fund --ignore-scripts
    prepare ;;
  dev)
    prepare
    go build -o "$state/router-dev" ./cmd/yolorouter
    go build -o "$state/mock-dev" ./lab/mock
    export YOLOROUTER_FINGERPRINT_BANK="$state/data.bin"
    export VITE_BACKEND_TARGET=http://127.0.0.1:8081
    pids=()
    cleanup() { trap - EXIT INT TERM; kill "${pids[@]}" 2>/dev/null || true; wait || true; }
    trap cleanup EXIT
    trap 'exit 130' INT TERM
    "$state/mock-dev" & pids+=($!)
    (cd "$state/dev" && exec "$state/router-dev" serve) & pids+=($!)
    (cd frontend && exec node node_modules/vite/bin/vite.js --host 127.0.0.1 --port 5173 --strictPort) & pids+=($!)
    for i in {1..60}; do
      for pid in "${pids[@]}"; do kill -0 "$pid" || exit 1; done
      if curl --noproxy '*' -fs http://127.0.0.1:5173/healthz >/dev/null; then break; fi
      sleep 1
    done
    for pid in "${pids[@]}"; do kill -0 "$pid" || exit 1; done
    node lab/seed.mjs dev
    while true; do for pid in "${pids[@]}"; do kill -0 "$pid" || exit 1; done; sleep 2; done ;;
  compile)
    arch=${2:-$(go env GOARCH)}
    case "$arch" in arm64|amd64) ;; *) exit 2;; esac
    test -s frontend/dist/index.html
    mkdir -p web/dist "$state/image"
    # Same generated output as make embed-frontend. Do not bundle stale chunks.
    node -e 'const fs=require("node:fs"); fs.rmSync("web/dist",{recursive:true}); fs.cpSync("frontend/dist","web/dist",{recursive:true})'
    export CGO_ENABLED=0 GOOS=linux GOARCH="$arch"
    go build -trimpath -tags release,embed -ldflags "-s -w -X github.com/yolorouter/yolorouter/internal/version.Version=lab-$(git rev-parse --short HEAD)" -o "$state/image/yolorouter-$arch" ./cmd/yolorouter
    go build -trimpath -ldflags '-s -w' -o "$state/image/mock-$arch" ./lab/mock ;;
  stage)
    prepare
    arch=$(go env GOARCH)
    if [[ ${2:-} != --prebuilt ]]; then
      (cd frontend && npx --no-install vue-tsc -b && npx --no-install vite build)
      bash lab/lab.sh compile "$arch"
      docker build --platform "linux/$arch" -f lab/Dockerfile -t yolorouter-lab:stage "$state/image"
    fi
    test "$(docker image inspect yolorouter-lab:stage --format '{{.Architecture}}')" = "$arch"
    compose up --pull never --no-build --wait --wait-timeout 100 -d
    node lab/seed.mjs stage ;;
  open) node lab/open.mjs "${2:-stage}" ;;
  down) compose down ;;
  status) compose ps ;;
  test) export LAB_ENV=${2:-stage}; cd lab; npm test ;;
  *) echo 'Usage: bash lab/lab.sh install|dev|stage|status|open [dev|stage]|test [dev|stage]|down'; exit 2 ;;
esac
