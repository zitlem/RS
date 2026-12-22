#!/usr/bin/env bash
# RSD for Mac and Linux: downloads the program from this project's latest release and runs it.
#   curl -fsSL https://github.com/zitlem/RSD/releases/latest/download/rsd.sh | bash
# Add "-s -- -minutes 30" after bash to change how long access lasts.
set -eu

main() {
    local base=https://github.com/zitlem/RSD/releases/latest/download
    local os arch name dir want got
    case "$(uname -s)" in
        Linux) os=linux ;;
        Darwin) os=darwin ;;
        *) echo "RSD does not support $(uname -s)." >&2; exit 1 ;;
    esac
    case "$(uname -m)" in
        x86_64 | amd64) arch=amd64 ;;
        arm64 | aarch64) arch=arm64 ;;
        armv6* | armv7*) arch=arm ;;
        *) echo "RSD does not support $(uname -m) processors." >&2; exit 1 ;;
    esac
    # A Raspberry Pi can run a 64-bit kernel with a 32-bit system.
    if [ "$os" = linux ] && [ "$arch" = arm64 ] && [ "$(getconf LONG_BIT)" = 32 ]; then arch=arm; fi
    name="rsd-$os-$arch"

    # Root gets its own folder, so it never runs a file an ordinary user could have replaced.
    dir="$HOME/.rsd"
    if [ "$(id -u)" = 0 ]; then dir="$HOME/.rsd-root"; fi
    mkdir -p "$dir"

    echo "Downloading RSD..."
    fetch "$base/$name" "$dir/rsd.part"
    fetch "$base/checksums.txt" "$dir/checksums.txt"
    want=$(awk -v n="$name" '$2 == n { print $1 }' "$dir/checksums.txt")
    if command -v sha256sum >/dev/null; then got=$(sha256sum "$dir/rsd.part"); else got=$(shasum -a 256 "$dir/rsd.part"); fi
    if [ -z "$want" ] || [ "${got%% *}" != "$want" ]; then
        echo "The download is damaged. Try again." >&2
        exit 1
    fi
    chmod 700 "$dir/rsd.part"
    mv -f "$dir/rsd.part" "$dir/rsd"

    # Pasted into a shell, this script is standard input, so read the answer from the terminal.
    if ! { : </dev/tty; } 2>/dev/null; then
        echo "Run this in a terminal window." >&2
        exit 1
    fi
    exec "$dir/rsd" -dir "$dir" "$@" </dev/tty
}

fetch() {
    if command -v curl >/dev/null; then
        curl -fsSL -o "$2" "$1"
    else
        wget -q -O "$2" "$1"
    fi
}

main "$@"
