# M10: Windows platform and D3D11 backend

## Status and decision

This is an implementation plan, not a backend implementation. The first Windows backend should be a Windows-only Win32 + D3D11 path that preserves the current renderer's output and leaves Linux/X11 + OpenGL unchanged. Do not add a stub backend or switch the live backend alias until the complete path builds and its rendering parity is verified.

The existing `justui/refs/nanoui/src/ui/d3d11.zig` and `shader.hlsl` are useful implementation references: they use D3D11 resources, HLSL with `SV_VertexID`/`SV_InstanceID`, texture resources and instanced draws. NanoUI also has separate device, texture, shader-cache and Windows modules; its broader HDR, glass and video features are outside this milestone. Adapt the simple batched renderer model rather than transplanting its larger renderer.

## Repository findings

- `justui/src/gpu/opengl.zig` is the only renderer backend. Its contract is `init(allocator)`, `deinit`, `begin(width, height, clear)`, `uploadGlyph`, `uploadColorGlyph`, `uploadRGBA`, and `flush(instances)`. `justui/src/gpu/backend.zig` aliases it directly as `Backend`.
- `justui/src/gpu/instance.zig` defines the shared 39-`f32` instance record (156 bytes). The OpenGL shader/backend render glyphs, color glyphs and images alongside clipped quads, rounded rectangles, borders, shadows and triangles using instancing and glyph/color/image textures. D3D11 must preserve these semantics, not just display solid rectangles.
- `justui/src/render/renderer.zig` constructs the backend with only an allocator and hands it the frame dimensions and instance slice. `justui/src/app.zig` creates the window before the renderer and calls `window.present()` after `renderer.flush()`.
- `justui/src/platform/window.zig` selects X11 only; `justui/src/platform/x11.zig` owns the window, event queue and presentation. A D3D11 swap chain must present the same device's back buffer that the renderer draws into, but the current backend initializer receives no window/device/surface and the window has no GPU-context contract. Decide ownership and pass an explicit shared surface/device context before implementing either module; do not hide this dependency in process-global state.
- `justui/build.zig` panics for every non-Linux target and currently wires Linux/X11/OpenGL libraries unconditionally. A source-only Windows module is therefore not an integrated Windows target.
- `justui/.zig-version` pins Zig 0.15.2. The installed compiler supports Windows targets, but `zig build -Dtarget=x86_64-windows-gnu` currently stops at the build-script guard (`justui currently targets Linux/X11`). No Windows SDK headers or `dxc`/`fxc` were found in this environment, and no Windows GUI/runtime is available for device or presentation testing.

## Implementation sequence

1. **Set the graphics-surface contract (parent integration).** Keep `Backend` selected per target and define explicit ownership/lifetime for the HWND, D3D11 device, immediate context, swap chain, render target and resize notifications. Prefer one device/context owned by a platform graphics surface and borrowed by the renderer; renderer initialization must receive that surface (or an equivalent typed context). Ensure `present` is called after the D3D11 flush and that Linux retains its current initialization order and behavior.
2. **Add Win32 windowing.** Implement `justui/src/platform/win32.zig` with the existing `Options`, `Window`, `Event`, `nextEvent`, `present` and `deinit` behavior as the compatibility target. Cover Unicode text input, keyboard and pointer events, focus, wheel, resize and close; use the main thread for UI work. Make the HWND available through the explicit graphics-surface contract, handle DPI/resize without polling, and keep Win32 declarations in Zig (no C shim).
3. **Add the D3D11 device and swap chain.** Create the device/context and a DXGI swap chain for the Win32 surface, acquire/recreate the back-buffer render target on resize, clear it in `begin`, and present it from the window. Check HRESULTs, release every COM object on partial initialization and teardown, and define a deliberate policy for device removal. Use the Windows SDK bindings or Zig declarations supported by the pinned compiler; keep device/swap-chain ownership single and explicit.
4. **Implement the batched backend.** Mirror the existing backend method contract once the context handoff is agreed. Upload the same `Instance` layout, generate the quad corners from vertex ID, submit instances in one `DrawInstanced` call per flush, and provide glyph, color-glyph and RGBA-image resources with the same dimensions, update and sampling behavior as OpenGL. Match blend state, viewport orientation and texture coordinate conventions.
5. **Port shader behavior, not just shader shape.** Port the OpenGL shader's render modes and clip logic to HLSL: grayscale/SDF glyphs, color glyphs, RGBA images, rounded fills/borders, shadows, triangles and clipping. Keep per-instance field offsets/layout explicit and test them against `@sizeOf(Instance)` and shader inputs. Compile shaders through a documented Windows-supported route (runtime D3D compiler or checked-in/build-produced bytecode); avoid making an unverified runtime compiler DLL a silent deployment requirement.
6. **Integrate target selection.** Update the build target guard and conditional system libraries, select Win32/D3D11 only on Windows, and leave Linux selection unchanged. Wire the new files through the parent-owned backend/window/app integration points; the backend module alone cannot make the project a Windows build.
7. **Verify before marking M10 done.** Cross-compile the actual Windows application with the pinned Zig version, then run a Windows smoke/golden test using D3D11 (WARP is suitable for CI). Compare representative output to the existing OpenGL golden for text, color glyphs/images, rounded boxes, borders, shadows, clipping and triangles. Exercise resize, repeated texture upload, event delivery, close, swap-chain recreation and clean teardown. Also rerun the Linux build/tests to guard the existing path. A successful cross-compile is necessary but not proof of rendering or presentation correctness.

## Completion gate

Do not mark the backend ready until all three are true: (1) the Windows target builds with the repository's pinned Zig toolchain, (2) a Windows D3D11/WARP smoke test renders the feature set above and survives resize/teardown, and (3) Linux/X11 tests and golden output remain unchanged. Until then, M10 platform polish remains open; this document records the work and blockers without introducing incomplete code.

## First runnable surface

The additional targets initially build only `primitives`. The Zig renderer hands an explicit graphics surface to the backend, and the platform window owns presentation and teardown. The same primitive batch goes through OpenGL, Metal, or D3D11 without using an alternate UI framework for drawing.

- Windows: `zig build -Dtarget=x86_64-windows-gnu -Doptimize=ReleaseSmall`. Run `zig-out/bin/primitives.exe` on Windows. On Linux, `scripts/verify-primitives-wine.sh` exercises color, clipping, resize, and close through Wine and Mesa; it is not a Windows-native hardware check.
- macOS: run `zig build run-primitives` on a Mac with the Xcode SDK. Cross-builds require an installed Apple SDK at `-Dmacos-sdk=...`.
- Run `scripts/package-primitives.sh windows` for a Windows ZIP, or `scripts/package-primitives.sh macos` on a Mac for an unsigned zipped app bundle. This is packaging for the demo only, not an installer or a signed/notarized release.

Counter, Dashboard, and Switchback still depend on the Linux platform services. Before calling the broader desktop port complete, port the input, system integration, and accessibility paths, then rerun the app-level checks on both native desktops.
