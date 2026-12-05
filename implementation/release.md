# M9: development and release markup

Run from the justui directory:

```sh
zig build run-counter                     # development, watches Counter.jui
zig build run-dashboard                   # development, watches Dashboard.jui
zig build run-counter -Dmarkup=release    # compiled markup, no file watcher
zig build -Doptimize=ReleaseSmall -Dmarkup=release -p zig-out/release
./scripts/verify-release.sh
```

Use a separate install prefix for compiled examples so markup files from an earlier development build do not remain beside the binaries. The development run target watches the source file directly. An installed development example watches its companion file, or an explicitly supplied path. A valid first document is required to open the window.

Development checks the watched file about every 120 ms. It handles direct writes and atomic replacements, rejects invalid revisions with file, line, and column, and keeps the previous UI and live Zig state. Focus follows stable element IDs; a reload cancels an in-progress pointer press so it cannot activate a replacement node.

Release uses the same parser, binding validation, and Tailwind resolver at comptime. The result is typed element and binding tables plus literal text, not raw .jui bytes. Runtime only composes bound text, dispatches events, and lays out/renders the prepared view. There is no markup file argument.

The verification script compares release and dev pixels and behavior, uses `nm` on an audit build with symbols retained to check for parser, watcher, and style resolver code, and checks the optimized binaries for raw markup. On Linux x86-64 with Zig 0.15.2, the stripped executables measured **153,144 bytes** for Counter and **204,216 bytes** for Dashboard. Those are file sizes, not the installed dependency footprint: the executables use system X11, OpenGL, FreeType, and GLib/GIO.
