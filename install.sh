#!/usr/bin/env bash
set -euo pipefail
umask 077

info() { if [[ -t 1 && ${TERM:-} != dumb && ! -v NO_COLOR ]]; then printf '\033[32m%s\033[0m\n' "$*"; else printf '%s\n' "$*"; fi; }
fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }
[[ $EUID -eq 0 ]] || fail "Run as root (sudo -i)."
[[ $(uname -s) == Linux && -d /run/systemd/system ]] || fail "Linux with running systemd is required."
base=/usr/local/lib/gost-ip6
launcher=/usr/local/bin/gost-ip6
repo=https://github.com/AD2L7ER/Gost-ip6
manager_version=1.0.1
manager_tag="manager-v$manager_version"
raw="https://raw.githubusercontent.com/AD2L7ER/Gost-ip6/$manager_tag"
install_only=0
source_build=0
force_update=0
for arg in "$@"; do
    case "$arg" in
        --install-only) install_only=1 ;;
        --build-from-source) source_build=1 ;;
        --update) force_update=1 ;;
        *) fail "Unknown option: $arg" ;;
    esac
done
link=
if [[ -e $launcher || -L $launcher ]]; then
    [[ -L $launcher ]] || fail "Existing gost-ip6 command; refusing to overwrite."
    link=$(readlink "$launcher")
    [[ $link == "$base/manager" || $link == "$base/manager.py" ]] || fail "Unexpected gost-ip6 symlink."
fi
if (( ! force_update && ! source_build )) && [[ $link == "$base/manager" && -f $base/manager && ! -L $base/manager && -x $base/manager ]]; then
    if installed_version=$("$base/manager" --version 2>/dev/null) && [[ $installed_version == "gost-ip6 $manager_version" ]]; then
        if (( install_only )); then
            exit 0
        fi
        exec "$launcher"
    fi
fi
command -v curl >/dev/null || fail "curl is required."
command -v sha256sum >/dev/null || fail "sha256sum is required."
mkdir -p "$base" /usr/local/bin
tmp=$(mktemp -d "$base/install.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
download() {
    curl --proto '=https' --tlsv1.2 -fsSL --retry 2 --connect-timeout 15 --max-time 180 \
        "$1" -o "$2"
}
if (( source_build )); then
    command -v go >/dev/null || fail "Install Go 1.18+ first: https://go.dev/dl/"
    go_version=$(go version | awk '{print $3}')
    if [[ ! $go_version =~ ^go([0-9]+)\.([0-9]+) ]] || (( BASH_REMATCH[1] < 1 || (BASH_REMATCH[1] == 1 && BASH_REMATCH[2] < 18) )); then
        fail "Go 1.18+ required."
    fi
    info "Downloading manager source..."
    download "$raw/main.go" "$tmp/main.go"
    info "Compiling manager locally (first build may take a few minutes)..."
    (cd "$tmp" && env GOTOOLCHAIN=local GO111MODULE=off CGO_ENABLED=0 go build -trimpath -o manager main.go)
else
    case $(uname -m) in
        x86_64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        i386|i486|i586|i686) arch=386 ;;
        armv5tel) arch=armv5 ;;
        armv6l) arch=armv6 ;;
        armv7l|armv8l) arch=armv7 ;;
        riscv64|s390x) arch=$(uname -m) ;;
        loongarch64) arch=loong64 ;;
        *) fail "No prebuilt binary for this CPU. Use --build-from-source with Go installed." ;;
    esac
    asset="gost-ip6-linux-$arch"
    release="$repo/releases/download/$manager_tag"
    info "Installing GOST manager v$manager_version ($arch)..."
    download "$release/checksums.txt" "$tmp/checksums.txt" || fail "Manager release not reachable. Check $repo/releases."
    download "$release/$asset" "$tmp/$asset" || fail "Manager binary unavailable for $arch."
    expected=$(awk -v name="$asset" '$2 == name || $2 == "*" name {print $1}' "$tmp/checksums.txt")
    [[ $expected =~ ^[0-9a-fA-F]{64}$ ]] || fail "Missing or invalid checksum for $asset."
    printf '%s  %s\n' "$expected" "$asset" > "$tmp/selected.sha256"
    (cd "$tmp" && sha256sum --check --status selected.sha256) || fail "Manager checksum mismatch."
    mv -- "$tmp/$asset" "$tmp/manager"
fi
chmod 755 "$tmp/manager"
installed_version=$("$tmp/manager" --version) || fail "Manager could not run on this system."
[[ $installed_version == "gost-ip6 $manager_version" ]] || fail "Downloaded manager version does not match $manager_version."
mv -f -- "$tmp/manager" "$base/manager"
ln -sfn "$base/manager" "$launcher"
rm -f -- "$base/manager.py"
rm -rf -- "$tmp"
trap - EXIT
info "GOST manager installed successfully."
if (( ! install_only )); then
    exec "$launcher"
fi
