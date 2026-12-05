# M8: widgets and advanced text

## Example design: Switchback

Switchback is a field-radio message log for a trail crew. Its job is to find the latest dispatch and answer it quickly. The transcript, not a row of metrics, is the first thing to read.

- **Color:** frost `#eaf3f3` for the log, snow `#f9fdfc` for the message area, slate ink `#23354c`, violet ink `#362c50` for the radio panel, signal coral `#f5a88f`, and bay blue `#426289` for outgoing traffic.
- **Type:** Lato for the whole application, with a large station name, a readable message size, and smaller timestamps. DejaVu Sans supplies script coverage where needed; the Linux color emoji font supplies emoji.
- **Layout:** a narrow, dark station panel next to a light log. Align message headers, transcript, and composer to one left edge. Put timestamps on the right where width permits. At narrow sizes the station panel disappears rather than compressing the editor.

```text
  Station panel      | North Ridge relay       live
  Switchback         |───────────────────────────────
  Dispatch (live)    | History divider
  What to listen for | │ Field notes and replies │
                      |───────────────────────────────
                      | Message…                Send
```

The first pass used message bubbles and separate cards. The second removes both: the history should read like a station log, with one continuous rail, sender-and-time rows, and quiet separators. The violet station panel is the one strong color field. No startup animation competes with the messages.

## Implementation

The example uses fixed-height virtual rows and generates sample history by index. It shapes and draws only visible rows, with a small overscan, rather than constructing a view tree for the entire log. The composer keeps edit state independently of the renderer. Shaping supplies visual caret positions and highlights for logical selections that span multiple visual runs. The example is local-only; sending adds an in-memory message, not a network transmission.

System libraries handle font shaping, bidirectional ordering, X11 input methods, and PNG/SVG decoding. The example and widget APIs are written in Zig; there is no browser or webview.

### API boundaries

- `widgets.input.Editor` owns UTF-8 bytes and selection offsets. Movement is by Unicode scalar, not by grapheme cluster. The composer is single-line.
- `widgets.list.visible` calculates a window of fixed-height rows; `widgets.scroll.Scroll` owns the clamped offset. The example provides the row data on demand. Variable-height virtualization is outside this milestone.
- `widgets.control` supplies button, checkbox, and slider state for native Zig views. `widgets.media.Image` decodes PNG or rasterizes SVG to an owned pixel buffer.
- The chat uses committed input from X11 input methods. Inline preedit display, clipboard integration, and native accessibility are not part of this milestone.
