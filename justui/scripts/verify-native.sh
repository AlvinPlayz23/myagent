#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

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
    if (( result != 0 )) && [[ -f "$tmp/app.log" ]]; then cat "$tmp/app.log" >&2; fi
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
    local bin=$1 title=$2
    shift 2
    "./zig-out/bin/$bin" "$@" >"$tmp/app.log" 2>&1 &
    pid=$!
    window=$(timeout 6 xdotool search --sync --onlyvisible --name "^justui / $title$")
    timeout 6 xdotool windowfocus --sync "$window"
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
    awk -F'[()]' 'NF == 3 && $2 ~ /^[0-9.]+([eE][-+]?[0-9]+)?$/ && $2 + 0 <= 0.012 { ok = 1 } END { exit !ok }' <<<"$metric" || {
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
save_capture primitives
same_golden
stop

# The number panel excludes focus, hover and button state, so its hash changes only with the count.
count_hash() {
    convert "$tmp/frame.png" -crop 220x74+230+209 +repage -format '%#' info:
}

count_is() {
    local hash
    capture || return 1
    hash=$(count_hash) || return 1
    [[ "$hash" == "$1" ]]
}

count_changed() {
    local hash
    capture || return 1
    hash=$(count_hash) || return 1
    [[ "$hash" != "$1" ]]
}

has_focus_at() {
    capture || return 1
    local value
    value=$(pixel "$1" 312)
    [[ $value =~ ^srgb\(([0-9]+), ]] && (( BASH_REMATCH[1] > 170 ))
}

start counter Counter
poll has_pixel 319 325 'srgb(112,227,192)'
[[ "$(pixel 503 327)" == 'srgb(29,46,66)' ]]
zero=$(count_hash)
save_capture counter

# At zero, Reset is disabled and skipped by forward and backward focus traversal.
xdotool key Tab
poll has_focus_at 200
xdotool key shift+Tab
poll has_focus_at 370

xdotool mousemove --window "$window" 319 325
poll has_pixel 319 325 'srgb(148,238,216)'
xdotool mousedown 1
poll has_pixel 319 325 'srgb(118,190,173)'
xdotool mouseup 1
poll count_changed "$zero"
one=$(count_hash)
[[ "$(pixel 359 312)" == 'srgb(213,190,247)' ]]
[[ "$(pixel 503 327)" == 'srgb(37,58,80)' ]]
save_capture counter-click

xdotool mousemove --window "$window" 15 15
xdotool key shift+Tab
poll has_focus_at 200
xdotool key space
poll count_is "$zero"

xdotool key Tab
poll has_focus_at 370
xdotool key Return
poll count_is "$one"
xdotool key Tab
poll has_focus_at 505
xdotool key Return
poll count_is "$zero"

timeout 6 xdotool windowsize --sync "$window" 520 420
poll has_pixel 70 185 'srgb(16,29,46)'
[[ "$(identify -format '%wx%h' "$tmp/frame.png")" == '520x420' ]]
save_capture counter-resized
stop
# Exercise a standard palette class that is not present in the shipped counter.
sed -e 's/{count}/42/' -e 's/bg-\[#70e3c0\]/bg-blue-500/' zig-out/bin/Counter.jui >"$tmp/Alternate.jui"
start counter Counter "$tmp/Alternate.jui"
poll has_pixel 319 325 'srgb(59,130,246)'
poll count_changed "$zero"
save_capture counter-alternate
stop

# Three columns, a card spanning two columns, and a full-width digest.
digest_hash() {
    convert "$tmp/frame.png" -crop 340x22+30+396 +repage -format '%#' info:
}

digest_changed() {
    capture && [[ "$(digest_hash)" != "$1" ]]
}

start dashboard Dashboard
poll has_pixel 215 115 'srgb(21,34,56)'
[[ "$(pixel 420 115)" == 'srgb(21,34,56)' ]]
[[ "$(pixel 600 115)" == 'srgb(21,34,56)' ]]
[[ "$(pixel 255 115)" != 'srgb(21,34,56)' ]]
[[ "$(pixel 255 200)" == 'srgb(21,34,56)' ]]
[[ "$(pixel 210 420)" == 'srgb(23,38,58)' ]]
[[ "$(pixel 701 419)" == 'srgb(23,38,58)' ]]
digest=$(digest_hash)
xdotool key Tab
xdotool key Return
poll digest_changed "$digest"
save_capture dashboard-reviewed

timeout 6 xdotool windowsize --sync "$window" 640 500
poll has_pixel 570 391 'srgb(85,212,174)'
[[ "$(identify -format '%wx%h' "$tmp/frame.png")" == '640x500' ]]
[[ "$(pixel 215 115)" != 'srgb(21,34,56)' ]]
[[ "$(pixel 215 200)" == 'srgb(21,34,56)' ]]
save_capture dashboard-resized
reviewed=$(digest_hash)
xdotool mousemove --window "$window" 570 391 click 1
poll digest_changed "$reviewed"
[[ "$(digest_hash)" == "$digest" ]]
stop

# Malformed markup must fail even with no X11 display, with an exact byte span converted to line/column.
expect_diagnostic() {
    local expected=$1 result=0
    timeout 6 env -u DISPLAY ./zig-out/bin/counter "$tmp/Invalid.jui" >"$tmp/app.log" 2>&1 || result=$?
    [[ "$result" == 1 ]]
    grep -Fx "$tmp/Invalid.jui:$expected" "$tmp/app.log" >/dev/null
}

printf '<div>\n  <p>{oops}</p>\n</div>\n' >"$tmp/Invalid.jui"
expect_diagnostic '2:7: unknown text binding'
printf '<div>\n  <p>Wrong</span>\n</div>\n' >"$tmp/Invalid.jui"
expect_diagnostic '2:11: mismatched closing tag'
printf '<div>\n  <p class="p-4 bg-blu-500">Style</p>\n</div>\n' >"$tmp/Invalid.jui"
expect_diagnostic '2:17: unknown class'
printf '<div class="grid grid-cols-0"/>\n' >"$tmp/Invalid.jui"
expect_diagnostic '1:18: unknown class'

echo "Native primitives golden, markup diagnostics, counter states, and dashboard grid passed."
