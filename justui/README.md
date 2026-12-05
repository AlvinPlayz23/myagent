# justui

A native UI engine written in Zig. The counter loads HTML-like `.jui` markup and binds directly to Zig state and handlers. The counter, dashboard, chat, and renderer demo open X11 windows and draw with OpenGL, without a browser or webview. Markup uses a shared [Tailwind utility subset](#style-with-utilities). Run watched markup in dev or compile the same documents into release binaries.

## Run

On Debian or Ubuntu, install [Zig 0.15.2](https://ziglang.org/download/) and the system dependencies, then launch an example from this directory:

```sh
./scripts/setup-linux.sh
zig build run-counter
zig build run-dashboard
zig build run-chat
zig build run-primitives
```

Use the mouse or Tab / Shift+Tab to move between the counter buttons, Enter or Space to activate, and Escape to close. The window is resizable. The counter needs a DejaVu Sans font at the default Ubuntu path; set `JUSTUI_FONT` to another font file if needed. The examples need a working X11 display and an OpenGL 3.3 context. Build optimized binaries with `zig build -Doptimize=ReleaseSmall`; they are installed under `zig-out/bin/`. The engine uses system X11, OpenGL, and FreeType. Switchback additionally uses HarfBuzz, FriBidi, libpng, librsvg, and GTK 3.

The basic markup renderer uses one FreeType font per renderer. Switchback, the advanced chat example, uses the shaped-text API for bidirectional messages and uses an additional texture atlas for color emoji.

## Try the chat demo

Switchback is a local field-radio log with a virtualized 100,000-message history. Scroll the log, drag its scrollbar, or use Page Up and Page Down. Type a reply and press Enter or click **Send**. Drag or use Shift plus an arrow key to select text in the composer. Use Tab to reach the **Follow latest** checkbox and **Text size** slider. Lato, DejaVu Sans, and Noto Color Emoji are installed by the Linux setup script.

Use Ctrl+A/C/X/V to select, copy, cut, and paste, or right-click the composer for the native Edit menu. Dropping local files adds their names to the draft; it does not open or upload them.

The example is local-only: it does not connect to a server or persist sent messages. The reusable widget and shaped-text APIs are available to Zig code; this milestone does not add new `.jui` tags.

## Edit the markup

Run `zig build run-counter` and edit [`examples/counter/Counter.jui`](examples/counter/Counter.jui) while the window is open. Saving a valid edit updates the UI without a rebuild or loss of Zig state. An invalid edit reports `file:line:column` and leaves the last good UI on screen. `zig build run-dashboard` works the same way. An installed dev binary watches the `.jui` next to it unless you pass a path.

Use `zig build -Dmarkup=release -Doptimize=ReleaseSmall -p zig-out/release` to embed the documents and validate them at compile time. The installed release binaries do not read markup files. See the [dev and release notes](../implementation/release.md) for details and size verification.

A document has one root; `div` containers hold child elements, and `p`, `span`, or `button` hold text. Text can contain named bindings like `{count}`. Buttons use a unique `id` and `on:click={increment}`, and can use `disabled={is_zero}`. Bindings name typed Zig functions, not snippets of Zig to evaluate. IDs use letters, digits, underscores, and hyphens. Mixed text and child tags, inline expression evaluation, and HTML entities are outside this subset.

## Style with utilities

Every `.jui` document uses the same default Tailwind resolver. For example:

```html
<button id="add" on:click={increment}
        class="px-4 py-2 rounded-lg bg-blue-500 text-white font-bold hover:bg-blue-400 focus:border-2 disabled:opacity-50">
  Add
</button>
```

The subset covers flexbox, grid, padding and gaps, sizing, colors, text size and weight, borders, corners, shadows, and opacity. Named colors use the Tailwind 3.4 palette; spacing uses a 4px base. Explicit classes applied to the same field win from left to right. Elements default to column flex layout; use `flex-row` to switch directions or `grid` to switch layout modes. Unknown or unsupported tokens report their precise location instead of silently doing nothing.

`hover:`, `focus:`, and `disabled:` can change paint, text color, and opacity without changing layout. Hover follows the hit element and its containers; focus and disabled state belong to controls. When states overlap, focus overrides hover on the same field and disabled suppresses both. Responsive, compound, and layout-changing variants are not supported.

Set `theme` on `markup.Bindings(State)` to override existing names or add new ones while retaining the built-in defaults:

```zig
.theme = .{
    .color_overrides = &.{.{ .name = "brand", .value = 0x70e3c0 }},
    .spacing_overrides = &.{.{ .name = "gutter", .value = 18 }},
},
```

The example override would allow `bg-brand p-gutter`. You can also resolve a class string in Zig using `justui.style.resolve` at runtime or `justui.style.resolveComptime` at compile time. That compile-time API produces style values, not a parsed `.jui` document. See the [M6 implementation notes](../implementation/style.md) for the supported syntax and limits.

## Lay out a grid

Use `grid grid-cols-3 gap-4` on a container and `col-span-2` on a child that should cover two tracks:

```html
<div class="grid grid-cols-3 gap-4">
  <div class="col-span-2 p-4 bg-slate-800"><p>Overview</p></div>
  <div class="p-4 bg-slate-700"><p>Summary</p></div>
</div>
```

Columns divide up the available width after padding and gaps. Items are placed left to right, starting a new row when the next span does not fit. See the [grid subset](../implementation/grid.md) for sizing and placement details and the [dashboard](examples/dashboard/Dashboard.jui) for a working example.

## Verify

```sh
zig build test --summary all
./scripts/verify-release.sh
```

Unit tests include selected, attributed fixtures from zafi/Taffy. See the [layout subset](src/layout/README.md) for supported features and limitations. The native test starts an Xvfb display with Mesa software OpenGL, compares rendered output to a golden image, and drives the real counter via mouse, keyboard, and resize, and verifies grid placement in the dashboard. It also verifies chat virtualization, message sending, X11 Compose input, and the compact layout, then launches the same counter binary with an edited markup file and checks source locations for invalid markup, bindings, and classes. To assess graphics performance and presentation timing, run the renderer demo against a real hardware-backed X11 display. Headless software rendering cannot validate the 60 fps hardware target or physical monitor sync.
On a hardware-backed display, run `zig build run-primitives -Doptimize=ReleaseFast -- --benchmark` for the 10,000-rounded-rectangle presentation benchmark. The demo reports the measured rate and whether a GLX swap-control extension is in use.

## Linux accessibility

Run `JUSTUI_ACCESSIBILITY=1 zig build run-counter`, `run-dashboard`, or `run-chat` on a desktop with an AT-SPI session. Assistive clients can read and activate controls; Switchback also exposes its composer and text-size slider. See the [accessibility notes](../implementation/accessibility.md) for verification and limits.

## Windows and macOS renderer demos

These targets currently build the Primitives demo only. Use `zig build -Dtarget=x86_64-windows-gnu` for Win32/D3D11, or `zig build run-primitives` on a Mac with Xcode for Cocoa/Metal. See the [alternate backend notes](../implementation/platform-backends.md) for packaging and verification status.

## Package on Linux

Run `./scripts/package-linux.sh --verify-runtime` to stage a release archive and smoke-test the extracted apps under Xvfb. See the [Linux packaging notes](../implementation/linux-packaging.md) for runtime dependencies and installation layout.

## Reference shelf

These are optional local references, never build dependencies. They are ignored by Git.

```sh
mkdir -p refs
git clone --depth 1 https://github.com/elcoosp/zsx refs/zsx
git clone --depth 1 https://github.com/Addonay/zafi refs/zafi
git clone --depth 1 https://github.com/DaviRain-Su/dgpui refs/dgpui
git clone --depth 1 https://github.com/yoyo-67/zig-ui refs/zig-ui
git clone --depth 1 https://github.com/justrach/nanoui refs/nanoui
```
