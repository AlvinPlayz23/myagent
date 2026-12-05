#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

if [[ "${1:-}" != --inside ]]; then
    exec xvfb-run -a -s '-screen 0 1280x900x24 -noreset' env LIBGL_ALWAYS_SOFTWARE=1 "$0" --inside
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
bin_dir="${JUSTUI_BIN_DIR:-./zig-out/bin}"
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
    "${JUSTUI_BIN_DIR:-$bin_dir}/$bin" "$@" >"$tmp/app.log" 2>&1 &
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
sed -e 's/{count}/42/' -e 's/bg-\[#70e3c0\]/bg-blue-500/' "$bin_dir/Counter.jui" >"$tmp/Alternate.jui"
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

# Verify the real composer and move the virtual log to the beginning and back.
chat_log_hash() {
    convert "$tmp/frame.png" -crop 685x390+280+150 +repage -format '%#' info:
}

chat_log_is() {
    capture && [[ "$(chat_log_hash)" == "$1" ]]
}

chat_log_changed() {
    capture && [[ "$(chat_log_hash)" != "$1" ]]
}

LC_ALL=C.UTF-8 XMODIFIERS=@im=none start chat Switchback
setxkbmap -option compose:ralt
poll has_pixel 10 10 'srgb(54,44,80)'
baseline=$(chat_log_hash)
save_capture chat
xdotool mousemove --window "$window" 1019 150 click 1
poll chat_log_changed "$baseline"
xdotool mousemove --window "$window" 966 120 click 1
poll chat_log_is "$baseline"

# Select a draft with Shift+Home, replace it, commit a Unicode character, and send.
xdotool mousemove --window "$window" 420 578 click 1
xdotool type --delay 60 --clearmodifiers 'Draft message'
xdotool key shift+Home
xdotool type --delay 60 --clearmodifiers 'South trail clear. Caf'
xdotool key --delay 125 Multi_key apostrophe e
poll has_pixel 910 578 'srgb(20,59,56)'
save_capture chat-draft
xdotool key Return
poll chat_log_changed "$baseline"
poll has_pixel 910 578 'srgb(215,230,228)'
save_capture chat-sent
composed=$(chat_log_hash)

timeout 6 xdotool windowsize --sync "$window" 560 580
poll has_pixel 10 10 'srgb(249,253,252)'
[[ "$(identify -format '%wx%h' "$tmp/frame.png")" == '560x580' ]]
save_capture chat-compact
stop

# The composed transcript must match the same message entered as a direct UTF-8 key.
LC_ALL=C.UTF-8 XMODIFIERS=@im=none start chat Switchback
poll chat_log_is "$baseline"
xdotool type --delay 60 --clearmodifiers 'South trail clear. Caf'
xdotool key --delay 160 U00e9
xdotool key Return
poll chat_log_is "$composed"
stop

# Check clipboard interoperability with a different native X11 client.
LC_ALL=C.UTF-8 XMODIFIERS=@im=none start chat Switchback
poll chat_log_is "$baseline"
clipboard_sample='Trailhead clear. Café is open.'
printf '%s' "$clipboard_sample" | xclip -selection clipboard -loops 1 -in
xdotool key ctrl+v
poll has_pixel 910 578 'srgb(20,59,56)'
xdotool key ctrl+a ctrl+c
[[ "$(timeout 4 xclip -selection clipboard -out)" == "$clipboard_sample" ]]
xdotool key ctrl+x
poll has_pixel 910 578 'srgb(215,230,228)'
[[ "$(timeout 4 xclip -selection clipboard -out)" == "$clipboard_sample" ]]
xdotool key ctrl+v Return
poll chat_log_changed "$baseline"
save_capture chat-clipboard
stop

# Exercise the platform-native menu against the system clipboard.
LC_ALL=C.UTF-8 XMODIFIERS=@im=none start chat Switchback
xdotool type --delay 40 'Field report'
xdotool key ctrl+a
poll has_pixel 910 578 'srgb(20,59,56)'
timeout 6 xdotool windowmove --sync "$window" 0 267
xdotool mousemove --window "$window" 420 578 click 3
# Keyboard commands queue on the display connection; allow the native popup to map first.
sleep .35
if [[ -n "${JUSTUI_CAPTURE_DIR:-}" ]]; then
    import -window root -crop 1030x629+0+267 +repage "PNG24:$JUSTUI_CAPTURE_DIR/native-menu.png"
fi
xdotool key Home Down Return
[[ "$(timeout 4 xclip -selection clipboard -out)" == 'Field report' ]]
timeout 6 xdotool windowfocus --sync "$window"
stop

# Change the source under the running instance, retaining both Zig state and last good UI.
hot="$tmp/Hot.jui"
cp "$bin_dir/Counter.jui" "$hot"
start counter Counter "$hot"
xdotool mousemove --window "$window" 15 15
poll has_pixel 319 325 'srgb(112,227,192)'
original_frame=$(convert "$tmp/frame.png" -format '%#' info:)
zero_live=$(count_hash)
xdotool key Tab Tab Return
poll count_changed "$zero_live"
retained=$(count_hash)
sed 's/bg-\[#70e3c0\]/bg-blue-500/' "$bin_dir/Counter.jui" >"$tmp/Hot.next"
mv "$tmp/Hot.next" "$hot"
poll has_pixel 319 325 'srgb(59,130,246)'
[[ "$(count_hash)" == "$retained" ]]
save_capture counter-live-edit
sed 's/bg-\[#70e3c0\]/bg-unknown-color/' "$bin_dir/Counter.jui" >"$hot"
poll grep -E "$hot:[0-9]+:[0-9]+: unknown class" "$tmp/app.log"
poll has_pixel 319 325 'srgb(59,130,246)'
[[ "$(count_hash)" == "$retained" ]]
sed 's/bg-\[#70e3c0\]/bg-violet-500/' "$bin_dir/Counter.jui" >"$hot"
poll has_pixel 319 325 'srgb(139,92,246)'
[[ "$(count_hash)" == "$retained" ]]
stop

if [[ -n "${JUSTUI_RELEASE_BIN_DIR:-}" ]]; then
    JUSTUI_BIN_DIR="$JUSTUI_RELEASE_BIN_DIR" start counter Counter
    xdotool mousemove --window "$window" 15 15
    poll has_pixel 319 325 'srgb(112,227,192)'
    [[ "$(convert "$tmp/frame.png" -format '%#' info:)" == "$original_frame" ]]
    xdotool key Tab Tab Return
    poll count_is "$retained"
    stop
fi

# Malformed markup must fail even with no X11 display, with an exact byte span converted to line/column.
expect_diagnostic() {
    local expected=$1 result=0
    timeout 6 env -u DISPLAY "$bin_dir/counter" "$tmp/Invalid.jui" >"$tmp/app.log" 2>&1 || result=$?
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

echo "Native primitives, markup, counter, dashboard, and chat checks passed."
