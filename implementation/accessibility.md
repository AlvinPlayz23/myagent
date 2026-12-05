# M10: Linux accessibility

Set `JUSTUI_ACCESSIBILITY=1` before running Counter, Dashboard, or Switchback in an AT-SPI desktop session. If there is no accessibility bus, the apps continue to work normally.

- The markup runner exposes visible labels and buttons. An assistive client can invoke an enabled button's action without sending a key or pointer event; disabled and stale actions are rejected. Focusable controls support programmatic keyboard focus.
- Switchback exposes its current transcript window, Send, Follow latest, its text-size slider, and the composer. The transcript remains virtualized. The composer supports reading and replacing text, placing the caret, and reading or changing one selection. The wire protocol uses Unicode scalar offsets, which are translated to validated UTF-8 byte boundaries before editing.
- D-Bus calls queue requests; only the UI thread changes application state. It checks requests against the current view before applying them. The composer remains single-line and keeps its existing input limit, including through accessibility requests.

After building the examples, run `./scripts/verify-accessibility.sh`. It starts its own X11 and D-Bus sessions and uses an external client to discover both apps, invoke actions, read/update the count, move focus, change the text size, and edit a real Unicode draft. Then run a screen-reader walkthrough on a desktop before claiming full assistive-technology compatibility. Text attributes/geometry and grapheme-aware editing are not part of this bridge.
