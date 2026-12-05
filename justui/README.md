# justui

A native UI engine written in Zig. The counter loads HTML-like `.jui` markup and binds directly to Zig state and handlers. The counter and renderer demo open X11 windows and draw with OpenGL, without a browser or webview. The [roadmap](../PLAN.md) covers the full Tailwind resolver, hot reload, and comptime release mode; those are not implemented yet.

## Run

On Debian or Ubuntu, install [Zig 0.15.2](https://ziglang.org/download/) and the system dependencies, then launch either example from this directory:

```sh
./scripts/setup-linux.sh
zig build run-counter
zig build run-primitives
```

Use the mouse or Tab / Shift+Tab to move between the counter buttons, Enter or Space to activate, and Escape to close. The window is resizable. The counter needs a DejaVu Sans font at the default Ubuntu path; set `JUSTUI_FONT` to another font file if needed. Both demos need a working X11 display and an OpenGL 3.3 context. Build optimized binaries with `zig build -Doptimize=ReleaseSmall`; they are installed under `zig-out/bin/`. The engine uses the system X11, OpenGL, and FreeType libraries.

The text layer supports one FreeType font per renderer, basic Latin text with line breaking, and one glyph atlas. Complex shaping, emoji, and bidirectional text are not in this foundation.

## Edit the markup

Edit [`examples/counter/Counter.jui`](examples/counter/Counter.jui) and relaunch `zig build run-counter`. For an already built binary, run `zig-out/bin/counter path/to/Counter.jui` to read that file without a Zig rebuild. With no argument, the binary reads the `Counter.jui` installed beside it; `zig build run-counter` reads the source file directly. Invalid files report `file:line:column` and exit before opening the window. There is no file watcher yet.

A document has one root; `div` containers hold child elements, and `p`, `span`, or `button` hold text. Text can contain named bindings like `{count}`. Buttons use a unique `id` and `on:click={increment}`, and can use `disabled={is_zero}`. Bindings name typed Zig functions, not snippets of Zig to evaluate. IDs use letters, digits, underscores, and hyphens. Mixed text and child tags, inline expression evaluation, and HTML entities are outside this subset.

The example's small [class allowlist](examples/counter/styles.zig) lets the markup select styles. Unknown class tokens are rejected. This is not the general Tailwind resolver.

## Verify

```sh
zig build test --summary all
zig build -Doptimize=ReleaseSmall
./scripts/verify-native.sh
```

Unit tests include selected, attributed fixtures from zafi/Taffy. See the [flexbox subset](src/layout/README.md) for supported features and limitations. The native test starts an Xvfb display with Mesa software OpenGL, compares rendered output to a golden image, and drives the real counter via mouse, keyboard, and resize. It also launches the same binary with an edited markup file and checks the source location reported for an invalid binding. To assess graphics performance and presentation timing, run the renderer demo against a real hardware-backed X11 display. Headless software rendering cannot validate the 60 fps hardware target or physical monitor sync.
On a hardware-backed display, run `zig build run-primitives -Doptimize=ReleaseFast -- --benchmark` for the 10,000-rounded-rectangle presentation benchmark. The demo reports the measured rate and whether a GLX swap-control extension is in use.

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
