#!/bin/sh

fail() {
    printf 'ctxtra installer: %s\n' "$*" >&2
    exit 1
}

download() {
    curl -q -fsSL --proto '=https' --connect-timeout 15 --speed-limit 1 --speed-time 30 "$@"
}

installed_link() {
    [ -L "$link" ] && [ "$(readlink "$link")" = "$binary" ]
}

main() {
    set -eu

    case $(uname -s) in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) fail "unsupported operating system: $(uname -s)" ;;
    esac
    case $(uname -m) in
        x86_64) arch=amd64 ;;
        arm64|aarch64) arch=arm64 ;;
        *) fail "unsupported architecture: $(uname -m)" ;;
    esac

    case ${HOME:-} in
        /*) ;;
        *) fail 'HOME must be an absolute path' ;;
    esac
    bin_dir=$HOME/.local/bin
    install_dir=$HOME/.local/lib/ctxtra
    link=$bin_dir/ctxtra
    binary=$install_dir/ctxtra
    if [ -e "$link" ] || [ -L "$link" ]; then
        installed_link || fail "$link already exists. Move it before installing."
    fi
    if [ -L "$binary" ] || { [ -e "$binary" ] && [ ! -f "$binary" ]; }; then
        fail "cannot install over $binary"
    fi

    releases=https://github.com/ctxtra/ctxtra/releases
    latest=$(download --head -o /dev/null -w '%{url_effective}' "$releases/latest") ||
        fail 'could not find the latest stable release'
    tag=${latest#"$releases/tag/"}
    printf '%s\n' "$tag" | LC_ALL=C grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' ||
        fail 'could not determine the latest stable release tag'
    archive=ctxtra_${tag#v}_${os}_${arch}.tar.gz
    assets=$releases/download/$tag

    mkdir -p "$bin_dir" "$install_dir"
    # Stage the binary beside its destination so the final rename is atomic.
    work=$(mktemp -d "$install_dir/.install.XXXXXXXX")
    trap 'rm -rf "$work"' EXIT
    trap 'exit 1' HUP INT TERM

    download -o "$work/checksums.txt" "$assets/checksums.txt" || fail "could not download checksums for $tag"
    expected=$(LC_ALL=C awk -v archive="$archive" '
        $2 == archive { count++; hash = $1 }
        END {
            if (count != 1 || length(hash) != 64 || hash !~ /^[0-9a-f]+$/) exit 1
            print hash
        }
    ' "$work/checksums.txt") || fail "no valid checksum for $archive"
    download -o "$work/$archive" "$assets/$archive" || fail "could not download $archive"
    if command -v sha256sum >/dev/null 2>&1; then
        actual=$(sha256sum <"$work/$archive")
    else
        actual=$(shasum -a 256 <"$work/$archive")
    fi
    [ "${actual%% *}" = "$expected" ] || fail "checksum mismatch for $archive"

    tar -xOzf "$work/$archive" ctxtra >"$work/ctxtra" || fail "could not extract ctxtra from $archive"
    [ -s "$work/ctxtra" ] || fail "$archive contains an empty binary"
    chmod 755 "$work/ctxtra"
    mv -f "$work/ctxtra" "$binary"
    if ! installed_link; then
        ln -sn "$binary" "$link" || installed_link || fail "could not link $link"
    fi

    printf 'Installed ctxtra %s at %s\n' "$tag" "$link"
    found=$(command -v ctxtra || true)
    if [ "$found" != "$link" ]; then
        printf '\n%s\n' 'Run this in your shell to use this install.' \
            '  export PATH="$HOME/.local/bin:$PATH"'
    fi
}

# A piped download must reach the end of the script before installation starts.
main
