#!/usr/bin/env bash
set -euo pipefail

apt=(apt-get)
if (( EUID != 0 )); then apt=(sudo apt-get); fi
"${apt[@]}" update
"${apt[@]}" install -y pkg-config libx11-dev libgl-dev libglx-dev libfreetype6-dev fonts-dejavu-core \
    libharfbuzz-dev libfribidi-dev librsvg2-dev libgtk-3-dev libatspi2.0-dev libcairo2-dev libpng-dev fonts-lato fonts-noto-color-emoji \
    libgl1-mesa-dri xvfb xauth xdotool xclip x11-xkb-utils imagemagick at-spi2-core dbus libglib2.0-bin

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
if ! command -v zig >/dev/null || [[ "$(zig version)" != "$(cat .zig-version)" ]]; then
    if command -v mise >/dev/null; then
        mise install "zig@$(cat .zig-version)"
        echo "Run Zig as: mise exec zig@$(cat .zig-version) -- zig"
    else
        echo "Install Zig $(cat .zig-version) from https://ziglang.org/download/." >&2
        exit 1
    fi
fi
