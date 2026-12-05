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

JUSTUI_ACCESSIBILITY=1 "${JUSTUI_RELEASE_BIN_DIR:-./zig-out/bin}/counter" >"$tmp/app.log" 2>&1 &
pid=$!
window=$(timeout 8 xdotool search --sync --onlyvisible --name '^justui / Counter$')
address=$(gdbus call --session --dest org.a11y.Bus --object-path /org/a11y/bus --method org.a11y.Bus.GetAddress | cut -d"'" -f2)
root=/org/a11y/atspi/accessible/root

dbus_call() {
    gdbus call --timeout 2 --address "$address" --dest "$1" --object-path "$2" --method "$3" "${@:4}"
}

app=
for ((i=0; i<40; i++)); do
    entries=$(dbus_call org.a11y.atspi.Registry "$root" org.a11y.atspi.Accessible.GetChildren)
    app=$(sed -nE "s/.*'(:[^']+)',.*$/\1/p" <<<"$entries")
    [[ -n $app ]] && break
    sleep .1
done
[[ -n $app ]]
dbus_call "$app" "$root" org.a11y.atspi.Accessible.GetChildren | grep -F "$root/window" >/dev/null

name_of() {
    dbus_call "$app" "$1" org.freedesktop.DBus.Properties.Get org.a11y.atspi.Accessible Name
}

items=$(dbus_call "$app" "$root/window" org.a11y.atspi.Accessible.GetChildren)
count=
increase=
while read -r item; do
    label=$(name_of "$item")
    if [[ $label == *"'0'"* ]]; then count=$item; fi
    if [[ $label == *'Increase'* ]]; then increase=$item; fi
done < <(grep -oE "$root/window/item_[a-zA-Z0-9_]+" <<<"$items")

[[ -n $count && -n $increase ]]
[[ "$(dbus_call "$app" "$increase" org.a11y.atspi.Accessible.GetRole)" == '(uint32 43,)' ]]
timeout 6 xdotool windowfocus --sync "$window"
xdotool key Tab Tab Return
for ((i=0; i<40; i++)); do
    value=$(name_of "$count")
    [[ $value == *"'1'"* ]] && break
    sleep .1
done
[[ $value == *"'1'"* ]]
xdotool key Escape
timeout 6 tail --pid="$pid" -f /dev/null
wait "$pid"
pid=
echo "AT-SPI discovers the native counter, reads its button role, and observes the updated count."
