#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != --inside ]]; then
    exec xvfb-run -a -s '-screen 0 1280x900x24' "$0" --inside
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
tmp=$(mktemp -d)
pid=
cleanup() {
    local status=$?
    if [[ -n $pid ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
    if [[ -n ${temp_prefix:-} ]]; then "$wineserver" -k 2>/dev/null || true; fi
    if ((status != 0)); then cat "$tmp/app.log" >&2; fi
    rm -rf -- "$tmp"
}
trap cleanup EXIT

export LC_ALL=C LIBGL_ALWAYS_SOFTWARE=1 WINEDEBUG=-all GALLIUM_DRIVER=${GALLIUM_DRIVER:-llvmpipe}
export JUSTUI_D3D11_WARP=${JUSTUI_D3D11_WARP:-1} LP_NUM_THREADS=${LP_NUM_THREADS:-1}
if [[ -z ${WINEPREFIX:-} ]]; then
    export WINEPREFIX="$tmp/wine"
    temp_prefix=1
    wineserver=${WINESERVER:-wineserver}
    if ! command -v "$wineserver" >/dev/null && [[ -x /usr/lib/wine/wineserver ]]; then wineserver=/usr/lib/wine/wineserver; fi
fi
wine=${WINE64:-wine64}
if ! command -v "$wine" >/dev/null && [[ -x /usr/lib/wine/wine64 ]]; then wine=/usr/lib/wine/wine64; fi
"$wine" "${JUSTUI_WINDOWS_EXE:-./zig-out/bin/primitives.exe}" >"$tmp/app.log" 2>&1 &
pid=$!
window=$(timeout 30 xdotool search --sync --onlyvisible --name '^justui / Primitives$' | tail -n 1)

test_frame() {
    local observed
    for ((i=0; i<100; i++)); do
        import -window "$window" "$tmp/frame.png"
        observed=$(convert "$tmp/frame.png" -format "%[pixel:p{$1,$2}]" info:)
        [[ $observed == "$3" ]] && return 0
        sleep .05
    done
    printf 'Expected %s at %s,%s, got %s\n' "$3" "$1" "$2" "$observed" >&2
    return 1
}

test_frame 130 165 'srgb(91,225,189)'
[[ "$(convert "$tmp/frame.png" -format '%[pixel:p{95,270}]' info:)" == 'srgb(28,44,65)' ]]
metric=$(compare -metric RMSE "$tmp/frame.png" tests/golden/primitives.png null: 2>&1 || true)
awk -F'[()]' 'NF == 3 && $2 ~ /^[0-9.]+([eE][-+]?[0-9]+)?$/ && $2 + 0 <= 0.012 { ok = 1 } END { exit !ok }' <<<"$metric" || {
    echo "D3D11 primitives differ from the golden image: $metric" >&2
    exit 1
}
if [[ -n "${JUSTUI_CAPTURE_DIR:-}" ]]; then
    mkdir -p "$JUSTUI_CAPTURE_DIR"
    convert "$tmp/frame.png" -strip "PNG24:$JUSTUI_CAPTURE_DIR/windows-primitives.png"
fi
timeout 6 xdotool windowsize --sync "$window" 640 480
test_frame 130 189 'srgb(91,225,189)'
timeout 6 xdotool windowfocus --sync "$window"
xdotool key Escape
timeout 6 tail --pid="$pid" -f /dev/null
wait "$pid"
pid=
echo "The Windows D3D11 demo rendered, resized, and exited under Wine."
