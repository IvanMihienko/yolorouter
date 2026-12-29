#!/usr/bin/env bash
# Keep the controller, installer and each worker out of the caller's home.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
sdk="$PWD/.scratch/protocol-refresh/sdk"
mkdir -p "$sdk"
home=$(mktemp -d "$sdk/controller-XXXXXXXX")
trap 'rm -rf -- "$home"' EXIT
clean() {
  env -i HOME="$home" HERMES_HOME="$home/.hermes" TMPDIR="$home" PATH=/usr/bin:/bin "$@"
}
py="$sdk/.venv/bin/python"
case "${1:-}" in
  install)
    uv=$(command -v uv)
    if [[ ! -x "$py" ]]; then
      clean "$uv" --no-config venv --no-python-downloads --python "$(command -v python3.13)" "$sdk/.venv"
    fi
    clean "$uv" --no-config --cache-dir "$sdk/.cache/uv" pip install --only-binary=:all: \
      --python "$py" -r lab/sdk/requirements.txt
    clean "$uv" --no-config pip check --python "$py"
    ;;
  test) clean "$py" -IB lab/sdk/test_runner.py ;;
  sdk-dev|sdk-stage) clean "$py" -IB lab/sdk/run.py "${1#sdk-}" --sdk-only ;;
  fixture|dev|stage)
    clean "$py" -IB lab/sdk/run.py "$1" --hermes-source "${LAB_HERMES_SOURCE:?set LAB_HERMES_SOURCE}" \
      --hermes-python "${LAB_HERMES_PYTHON:?set LAB_HERMES_PYTHON}"
    ;;
  *) printf 'Usage: bash lab/sdk/smoke.sh install|test|fixture|dev|stage|sdk-dev|sdk-stage\n' >&2; exit 2 ;;
esac
