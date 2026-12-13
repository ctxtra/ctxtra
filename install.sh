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

add_path_to() (
    profile=$1
    marker='# PATH set by the ctxtra installer'
    if [ -e "$profile" ] || [ -L "$profile" ]; then
        if [ ! -f "$profile" ] || [ ! -r "$profile" ]; then
            printf 'Could not update %s\n' "$profile" >&2
            return 1
        fi
        if grep -Fqx "$marker" "$profile"; then
            return 0
        fi
    fi
    if mkdir -p "${profile%/*}" && printf '\n%s\n%s\n' "$marker" "$2" >>"$profile"; then
        printf 'Added ~/.local/bin to PATH in %s\n' "$profile"
    else
        printf 'Could not update %s\n' "$profile" >&2
        return 1
    fi
)

configure_path() {
    sh_path='case ":${PATH:-}:" in
    *":$HOME/.local/bin:"*) ;;
    *) export PATH="$HOME/.local/bin${PATH:+:$PATH}" ;;
esac'
    shell=${SHELL:-}
    case ${shell##*/} in
        zsh)
            dir=${ZDOTDIR:-$HOME}
            case $dir in /*) add_path_to "$dir/.zshrc" "$sh_path" ;; *) return 1 ;; esac
            ;;
        bash)
            login_profile=$HOME/.profile
            for candidate in "$HOME/.bash_profile" "$HOME/.bash_login"; do
                if [ -f "$candidate" ] && [ -r "$candidate" ]; then
                    login_profile=$candidate
                    break
                fi
            done
            result=0
            add_path_to "$login_profile" "$sh_path" || result=1
            add_path_to "$HOME/.bashrc" "$sh_path" || result=1
            return "$result"
            ;;
        fish)
            dir=${XDG_CONFIG_HOME:-$HOME/.config}
            case $dir in /*) ;; *) dir=$HOME/.config ;; esac
            add_path_to "$dir/fish/config.fish" 'contains -- "$HOME/.local/bin" $PATH; or set -gx PATH "$HOME/.local/bin" $PATH'
            ;;
        *) return 1 ;;
    esac
}

main() {
    set -eu

    if [ "$#" -gt 1 ]; then
        fail 'usage: install.sh [VERSION]'
    fi
    tag=
    if [ "$#" = 1 ]; then
        tag=v${1#v}
        printf '%s\n' "$tag" | LC_ALL=C grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$' ||
            fail "not a release version: $1"
    fi

    case $(uname -s) in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) fail "unsupported operating system: $(uname -s)" ;;
    esac
    case $(uname -m) in
        x86_64)
            arch=amd64
            # A shell under Rosetta reports x86_64 on Apple silicon.
            if [ "$os" = darwin ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
                arch=arm64
            fi
            ;;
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
    fresh=true
    if [ -e "$link" ] || [ -L "$link" ]; then
        installed_link || fail "$link already exists. Move it before installing."
        fresh=false
    fi
    if [ -L "$binary" ] || { [ -e "$binary" ] && [ ! -f "$binary" ]; }; then
        fail "cannot install over $binary"
    fi

    releases=https://github.com/ctxtra/ctxtra/releases
    if [ -z "$tag" ]; then
        latest=$(download --head -o /dev/null -w '%{url_effective}' "$releases/latest") ||
            fail 'could not find the latest stable release'
        tag=${latest#"$releases/tag/"}
        printf '%s\n' "$tag" | LC_ALL=C grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' ||
            fail 'could not determine the latest stable release tag'
    fi
    archive=ctxtra_${tag#v}_${os}_${arch}.tar.gz
    assets=$releases/download/$tag

    mkdir -p "$bin_dir" "$install_dir"
    # Stage the binary beside its destination so the final rename is atomic.
    work=$(mktemp -d "$install_dir/.install.XXXXXXXX")
    trap 'rm -rf "$work"' EXIT
    trap 'exit 1' HUP INT TERM

    download -o "$work/checksums.txt" "$assets/checksums.txt" || fail "could not download checksums for $tag. Is it a release?"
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
    case :${PATH:-}: in
        *":$bin_dir:"*)
            found=$(command -v ctxtra || true)
            if [ "$found" != "$link" ]; then
                printf 'Your shell finds %s before %s on PATH.\nTo use this install by name, put ~/.local/bin first on PATH.\n' \
                    "$found" "$link" >&2
            fi
            return 0
            ;;
    esac
    if [ "${CTXTRA_NO_MODIFY_PATH:-}" = 1 ]; then
        printf 'Skipped PATH setup. Add ~/.local/bin to PATH to run ctxtra by name.\n'
    elif configure_path; then
        printf 'Open a new terminal to run ctxtra by name.\n'
    else
        printf 'Add ~/.local/bin to your shell\047s PATH to run ctxtra by name.\n' >&2
    fi
    if [ "$fresh" = true ]; then
        printf 'Until then, use its full path:\n  "$HOME/.local/bin/ctxtra" onboard\n'
    fi
}

# A piped download must reach the end of the script before installation starts.
main "$@"
