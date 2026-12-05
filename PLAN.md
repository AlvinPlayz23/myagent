# justui

**Goal:** a native UI engine in Zig. Author interfaces in HTML-like `.jui` files with Tailwind utility classes; write the state, event handlers, and other application logic in Zig. Ship a small native binary with no browser, DOM, webview, JIT, or runtime CSS engine.

Development should parse markup at runtime and reload it on save without recompiling Zig. Release should embed and parse the same files at comptime, validate markup, styles, and bindings, and retain only the resolved UI and styles. Diagnostics should identify the source file, line, and column. Low single-digit MB is a release target, not a measured guarantee.

The implementation lives in [justui/](justui/). See [implementation/](implementation/) for milestone decisions and verification.

## Scope

- GPU-rendered quads, SDF shapes, and a glyph atlas; native platform and GPU backends are separate. Start on Linux/X11 with OpenGL, then expand to Metal and D3D11. Mobile comes later.
- Implement a documented subset of flexbox, grid, spacing, sizing, color, typography, borders, shadows, and state variants; validate layout against upstream fixtures. No full CSS/browser compatibility, floats, sticky positioning, CSS animations, or web target.
- Prefer a small, useful widget set: text, input, scroll, virtualized lists, images, SVG, and basic controls. Examples should drive the API.

## Phase 0 — Reference shelf and repo setup

Pin Zig in the build manifest and keep reference clones out of Git. See [reference setup](justui/README.md#reference-shelf). Use [zsx](https://github.com/elcoosp/zsx) for markup and diagnostics, [zafi](https://github.com/Addonay/zafi) for Taffy-derived layout and fixtures, [dgpui](https://github.com/DaviRain-Su/dgpui) for glyph shaping and rendering, [zig-ui](https://github.com/yoyo-67/zig-ui) for comptime utility classes, and [nanoui](https://github.com/justrach/nanoui) for platform/GPU separation, immediate-mode UI, and virtualization. The engine is a standalone Zig package inside this checkout.

## Milestones

Phase 0 and M1–M9 are implemented on Linux/X11. Hardware presentation timing is not yet verified. See the [runtime markup notes](implementation/markup.md), [Tailwind subset](implementation/style.md), [grid subset](implementation/grid.md), [M8 widget notes](implementation/widgets.md), and [M9 build modes](implementation/release.md).

1. **Window and GPU foundation.** Resizable native window, event loop, vsync where supported, backend boundary, clear → triangle → textured quad, plus batched colored quads. Start with one desktop OS and OpenGL.
2. **Renderer primitives.** One instanced draw per batch; orthographic pixel coordinates, SDF corners, borders and shadows, clipping for scrolling, and golden images. Target 10,000 rounded rectangles at 60 fps on a hardware GPU; verify clipping independently of throughput.
3. **Basic text.** FreeType to a single glyph atlas with LRU eviction; simple line breaking and ASCII/Latin text mixed with shapes in the quad batch. Verify sharp scaling and atlas reuse. Defer shaping, emoji, and bidi.
4. **UI runtime and flexbox.** An immediate-mode Zig builder with cached interaction state, hit testing, hover/press, focus order, and keyboard activation. Implement flexbox from scratch and grow coverage with real zafi/Taffy fixtures. Deliver a pure Zig counter.
5. **Runtime `.jui` markup.** Lexer → span-aware AST → lower to the same builder. Lowercase HTML-like tags, `class="…"`, `{zig_expr}`, and `on:click={handler}`; resolve expressions and handlers using an explicitly typed Zig binding boundary in dev mode (no arbitrary Zig compilation on save). Deliver a counter driven by `Counter.jui` and file/line/column errors. Use the same parser at comptime in M9.
6. **Tailwind resolver.** Compile utility tokens into style structs; support an overridable palette and spacing scale plus `hover:`, `focus:`, and `disabled:` variants. Cover flex, spacing, sizing, color, typography, borders, and shadows. Unknown classes must report a precise span; keep a small runtime path for M9. Defer media queries.
7. **Grid.** Port zafi/Taffy's grid algorithms rather than guessing at CSS behavior. Verify track sizing, `grid-cols-*`, `col-span-*`, and gap against upstream fixtures.
8. **Widgets and advanced text.** Button, text input, scroll view, virtualized list, image, SVG, checkbox, and slider. HarfBuzz shaping, emoji/color atlas, bidi, selection, and IME. Prove with a chat app and a virtualized 100,000-message history.
9. **Dev/release split.** Watch and reload runtime-parsed markup in dev; use `@embedFile`, the same comptime parser, and static style resolution in release. Run the same example in both modes; verify parser code is not in release with `nm`, and publish a reproducible binary size measurement.
10. **Platform polish.** Native clipboard, menus, drag-and-drop, accessibility, per-OS packaging, and Metal/D3D11 backends. Use each new platform's real devices or desktop environment to verify behavior.

    Linux clipboard, menus, drag-and-drop, and packaging are tracked in the [M10 platform notes](implementation/platform.md). Linux AT-SPI actions, focus, editable text, and slider control work. Windows/D3D11 and macOS/Metal target the Primitives demo first; native verification and full application ports remain acceptance gates.

## Target authoring syntax

A file per component keeps markup editable by normal HTML tools and lets an agent iterate without rebuilding the Zig application:

```html
<!-- examples/counter/Counter.jui -->
<div class="flex-col w-64 p-4 gap-3 bg-zinc-900 rounded-xl">
  <p class="text-xl font-bold text-white">Count: {count}</p>
  <button on:click={increment}
          class="px-4 py-2 rounded-lg bg-blue-500 hover:bg-blue-400 text-white">
    Increment
  </button>
</div>
```

Named bindings and handlers reference Zig values and functions; supporting arbitrary Zig expressions would require source generation, not evaluating string contents from the comptime parser.

## Cross-cutting checks

Run Zig unit tests, upstream layout fixtures (starting at M4), and renderer golden images in CI. Add parser tests for malformed markup and exact spans once markup lands. Keep examples growing from counter → todo → chat → dashboard. Only claim layout coverage for the upstream cases actually exercised.

## Follow-up — reusable .jui components

Add explicit React-style imports, PascalCase component calls, typed Zig props and callbacks, and scoped IDs. Development reloads shared component files; release resolves the graph at comptime and ships no import loader. See the [component implementation plan](implementation/components.md). This is planned work, not part of M9 or M10.
