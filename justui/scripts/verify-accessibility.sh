#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != --inside ]]; then
    exec xvfb-run -a env LIBGL_ALWAYS_SOFTWARE=1 dbus-run-session -- "$0" --inside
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
    if ((result != 0)); then cat "$tmp/app.log" >&2; fi
    rm -rf -- "$tmp"
}
trap cleanup EXIT

bin_dir="${JUSTUI_RELEASE_BIN_DIR:-./zig-out/bin}"
root=/org/a11y/atspi/accessible/root
address=$(gdbus call --session --dest org.a11y.Bus --object-path /org/a11y/bus --method org.a11y.Bus.GetAddress | cut -d"'" -f2)

dbus_call() {
    gdbus call --timeout 2 --address "$address" --dest "$1" --object-path "$2" --method "$3" "${@:4}"
}

call() {
    dbus_call "$app" "$@"
}

start() {
    local binary=$1 title=$2
    JUSTUI_ACCESSIBILITY=1 "$bin_dir/$binary" >"$tmp/app.log" 2>&1 &
    pid=$!
    window=$(timeout 8 xdotool search --sync --onlyvisible --name "^justui / $title$")
    app=
    for ((i=0; i<40; i++)); do
        entries=$(dbus_call org.a11y.atspi.Registry "$root" org.a11y.atspi.Accessible.GetChildren)
        while read -r candidate; do
            actual=$(dbus_call "$candidate" "$root" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Accessible Name 2>/dev/null || true)
            if [[ $actual == *"justui / $title"* ]]; then
                app=$candidate
                break
            fi
        done < <(grep -oE ":[0-9]+\.[0-9]+" <<<"$entries")
        [[ -n $app ]] && break
        sleep .1
    done
    [[ -n $app ]]
    call "$root" org.a11y.atspi.Accessible.GetChildren | grep -F "$root/window" >/dev/null
    timeout 6 xdotool windowfocus --sync "$window"
}

stop() {
    xdotool key Escape
    timeout 6 tail --pid="$pid" -f /dev/null
    wait "$pid"
    pid=
}

wait_value() {
    local expected=$1 actual
    shift
    for ((i=0; i<40; i++)); do
        actual=$(call "$@" 2>/dev/null || true)
        if [[ $actual == "$expected" ]]; then return; fi
        sleep .1
    done
    printf 'Expected %s, got %s (%s)\n' "$expected" "$actual" "$*" >&2
    return 1
}

start counter Counter

name_of() {
    dbus_call "$app" "$1" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Accessible Name
}

items=$(dbus_call "$app" "$root/window" org.a11y.atspi.Accessible.GetChildren)
count=
increase=
reset=
while read -r item; do
    label=$(name_of "$item")
    if [[ $label == *"'0'"* ]]; then count=$item; fi
    if [[ $label == *'Increase'* ]]; then increase=$item; fi
    if [[ $label == *'Reset'* ]]; then reset=$item; fi
done < <(grep -oE "$root/window/item_[a-zA-Z0-9_]+" <<<"$items")

[[ -n $count && -n $increase && -n $reset ]]
[[ "$(call "$increase" org.a11y.atspi.Accessible.GetRole)" == '(uint32 43,)' ]]
[[ "$(call "$reset" org.a11y.atspi.Action.DoAction 0)" == '(false,)' ]]
[[ "$(call "$increase" org.a11y.atspi.Action.DoAction 0)" == '(true,)' ]]
wait_value "(<'1'>,)" "$count" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Accessible Name
[[ "$(call "$reset" org.a11y.atspi.Action.DoAction 0)" == '(true,)' ]]
wait_value "(<'0'>,)" "$count" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Accessible Name
stop

start chat Switchback
input="$root/window/item_composer"
send="$root/window/item_send"
zoom="$root/window/item_zoom"
follow="$root/window/item_follow"
wait_value "(<15.0>,)" "$zoom" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Value CurrentValue
call "$zoom" org.freedesktop.DBus.Properties.Set org.a11y.atspi.Value CurrentValue "<16.0>" >/dev/null
wait_value "(<16.0>,)" "$zoom" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Value CurrentValue
[[ "$(call "$follow" org.a11y.atspi.Action.DoAction 0)" == "(true,)" ]]
[[ "$(call "$input" org.a11y.atspi.Component.GrabFocus)" == "(true,)" ]]
wait_value "('',)" "$input" org.a11y.atspi.Text.GetText -- 0 -1
[[ "$(call "$input" org.a11y.atspi.EditableText.SetTextContents 'Café trail')" == '(true,)' ]]
wait_value "('Café trail',)" "$input" org.a11y.atspi.Text.GetText -- 0 -1
[[ "$(call "$input" org.a11y.atspi.EditableText.InsertText 4 ' 🌲' 5)" == '(true,)' ]]
wait_value "('Café 🌲 trail',)" "$input" org.a11y.atspi.Text.GetText -- 0 -1
[[ "$(call "$input" org.a11y.atspi.Text.AddSelection 4 6)" == '(true,)' ]]
wait_value '(4, 6)' "$input" org.a11y.atspi.Text.GetSelection 0
if [[ -n "${JUSTUI_CAPTURE_DIR:-}" ]]; then
    mkdir -p "$JUSTUI_CAPTURE_DIR"
    import -window "$window" "PNG24:$JUSTUI_CAPTURE_DIR/atspi-composer.png"
fi
[[ "$(call "$input" org.a11y.atspi.EditableText.DeleteText 4 6)" == '(true,)' ]]
wait_value "('Café trail',)" "$input" org.a11y.atspi.Text.GetText -- 0 -1
[[ "$(call "$input" org.a11y.atspi.Text.SetCaretOffset 3)" == '(true,)' ]]
wait_value '(<3>,)' "$input" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Text CaretOffset
[[ "$(call "$send" org.a11y.atspi.Action.DoAction 0)" == '(true,)' ]]
wait_value "('',)" "$input" org.a11y.atspi.Text.GetText -- 0 -1
stop
echo "AT-SPI discovers and activates controls and edits UTF-8 text in the native composer."
