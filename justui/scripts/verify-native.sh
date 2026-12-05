#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != --inside ]]; then
    exec xvfb-run -a -s '-screen 0 1280x900x24' env LIBGL_ALWAYS_SOFTWARE=1 "$0" --inside
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
tmp=$(mktemp -d)
pid=
cleanup() {
    local result=$?
    if [[ -n "$pid" ]]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" 2>/dev/null || true
    fi
    if (( result != 0 )); then cat "$tmp"/app.log >&2; fi
    rm -rf -- "$tmp"
}
trap cleanup EXIT

poll() {
    local i
    for ((i=0; i<80; i++)); do
        if "$@"; then return 0; fi
        sleep .05
    done
    echo "Timed out waiting for: $*" >&2
    return 1
}

start() {
    "./zig-out/bin/$1" >"$tmp/app.log" 2>&1 &
    pid=$!
    window=$(timeout 6 xdotool search --sync --onlyvisible --name "^justui / $2$")
    xdotool windowfocus --sync "$window"
}

stop() {
    xdotool key Escape
    timeout 6 tail --pid="$pid" -f /dev/null
    wait "$pid"
    pid=
}

capture() {
    import -window "$window" "$tmp/frame.png"
}

pixel() {
    convert "$tmp/frame.png" -format "%[pixel:p{$1,$2}]" info:
}

has_pixel() {
    capture && [[ "$(pixel "$1" "$2")" == "$3" ]]
}

same_golden() {
    local metric
    metric=$(compare -metric RMSE "$tmp/frame.png" tests/golden/primitives.png null: 2>&1 || true)
    awk -F'[()]' 'NF == 3 && $2 + 0 <= 0.012 { ok = 1 } END { exit !ok }' <<<"$metric" || {
        echo "Primitives differ from the golden image: $metric" >&2
        return 1
    }
}

save_capture() {
    if [[ -n "${JUSTUI_CAPTURE_DIR:-}" ]]; then
        mkdir -p -- "$JUSTUI_CAPTURE_DIR"
        convert "$tmp/frame.png" -alpha off -strip "PNG24:$JUSTUI_CAPTURE_DIR/$1.png"
    fi
}

start primitives Primitives
poll has_pixel 130 165 'srgb(91,225,189)'
[[ "$(pixel 95 280)" == 'srgb(91,225,189)' ]]
[[ "$(pixel 95 270)" == 'srgb(28,44,65)' ]]
same_golden
save_capture primitives
stop

start counter Counter
# Counter interaction assertions follow once its initial frame is captured.
poll has_pixel 4 4 'srgb(13,23,37)'
save_capture counter
stop
