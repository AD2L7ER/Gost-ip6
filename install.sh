#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $EUID -eq 0 ]] || { echo "Run as root (sudo -i)." >&2; exit 1; }
[[ $(uname -s) == Linux && -d /run/systemd/system ]] || { echo "Linux with running systemd is required." >&2; exit 1; }
base=/usr/local/lib/gost-ip6
launcher=/usr/local/bin/gost-ip6
mkdir -p "$base" /usr/local/bin
if [[ -e $launcher || -L $launcher ]]; then
    [[ -L $launcher ]] || { echo "Existing gost-ip6 command; refusing to overwrite." >&2; exit 1; }
    link=$(readlink "$launcher")
    [[ $link == "$base/manager" || $link == "$base/manager.py" ]] || { echo "Unexpected gost-ip6 symlink." >&2; exit 1; }
fi
if ! command -v go >/dev/null || ! command -v curl >/dev/null; then
    command -v apt-get >/dev/null || { echo "Install Go 1.18+, curl and CA certificates first." >&2; exit 1; }
    apt-get update
    apt-get install -y golang-go curl ca-certificates
fi
go_version=$(go version | awk '{print $3}')
if [[ ! $go_version =~ ^go([0-9]+)\.([0-9]+) ]] || (( BASH_REMATCH[1] < 1 || (BASH_REMATCH[1] == 1 && BASH_REMATCH[2] < 18) )); then
    echo "Go 1.18+ required; install a supported Go compiler from https://go.dev/dl/." >&2
    exit 1
fi
tmp=$(mktemp -d "$base/build.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
curl --proto '=https' --tlsv1.2 -fsSL --retry 2 --connect-timeout 15 --max-time 120 \
    https://raw.githubusercontent.com/AD2L7ER/Gost-ip6/main/main.go -o "$tmp/main.go"
(cd "$tmp" && env GOTOOLCHAIN=local GO111MODULE=off CGO_ENABLED=0 go build -trimpath -o manager main.go)
"$tmp/manager" --help >/dev/null
chmod 755 "$tmp/manager"
mv -f -- "$tmp/manager" "$base/manager"
ln -sfn "$base/manager" "$launcher"
rm -f -- "$base/manager.py"
rm -rf -- "$tmp"
trap - EXIT
if [[ ${1:-} == --install-only ]]; then
    echo "GOST manager installed."
else
    exec "$launcher" "$@"
fi
