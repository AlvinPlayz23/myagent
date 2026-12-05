# M10: alternate desktop graphics backends

Counter, Dashboard, and Switchback still target Linux/X11. The shared Primitives example has additional Win32/D3D11 and Cocoa/Metal targets. These are renderer and window foundations, not full application ports.

The Zig renderer passes an explicit window surface into each native bridge. A backend owns its GPU resources and uses the same 156-byte instance record, top-left coordinate system, and draw modes as OpenGL. The window handles resize, presentation, and teardown. The implementations are informed by NanoUI's `src/ui/d3d11.zig`, `src/ui/metal.zig`, and companion shaders; the Zig renderer and primitives demo are unchanged across the three platforms.

## Windows

Build a Win32 x86-64 executable from the justui directory:

```sh
zig build -Dtarget=x86_64-windows-gnu -Doptimize=ReleaseSmall
./scripts/package-primitives.sh windows
```

Run `zig-out/bin/primitives.exe` on Windows. The backend tries a hardware device, then WARP; set `JUSTUI_D3D11_WARP=1` to choose WARP directly. It uses Windows' `D3DCompiler_47.dll` for the embedded shader. The ZIP is unsigned.

`./scripts/verify-primitives-wine.sh` compares the Wine-rendered D3D11 demo to the OpenGL golden under Xvfb/Mesa and exercises resize and Escape. This is a compatibility check, not a native Windows desktop or GPU check.

## macOS

On a Mac with an installed Xcode SDK:

```sh
zig build run-primitives
./scripts/package-primitives.sh macos
```

Cocoa owns the window/delegate and its `CAMetalLayer`. Metal renders the shared instances, and atlas uploads are ordered with draws. The packaging script builds an unsigned app bundle. Cross-builds require an installed Apple SDK at `-Dmacos-sdk=...`; this workspace has neither it nor a Mac desktop, so the Objective-C bridge and Metal shader have not been compiled or run here. The Zig demo and ABI wrapper do cross-compile to an arm64 Mach-O object. The native build/package workflow is a gate, not evidence of a successful run.

## Remaining acceptance

Run the demo on Windows and macOS natively, check resize, DPI changes and GPU teardown, and compare hardware/software outputs to the golden. Then port keyboard/mouse/IME, clipboard, drag-and-drop, native menus and the accessibility bridge to both hosts before enabling the other examples. Finish desktop screen-reader walkthroughs on each OS.
