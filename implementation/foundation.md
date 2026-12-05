# Foundation: Phase 0 and M1–M4

- Keep the Zig engine separate from the existing Go application. Native binaries use Linux/X11, GLX/OpenGL 3.3, and FreeType; the on-disk font is a system dependency. There is no browser or window toolkit.
- Give the platform layer ownership of the native window, context, input, and swap timing. Keep pixel projection, clipping, shape/text batching, and texture lifetime below the application layer.
- Clip each primitive in the fragment shader so different clip rectangles do not split the instanced draw.
- Use one SDF atlas at a reference raster size. Flush outstanding GPU work before recycling a slot referenced by that batch; otherwise text already submitted for the frame could show the replacement glyph.
- Layout stays independent of windowing and rendering. Measure text before flex layout; rebuild the view from Zig state and keep interaction state by stable control ID. The example deliberately keeps state and rendering separate.
- CI runs upstream fixture subsets and a native software-OpenGL smoke/golden test. Software rendering can verify pixels and interactions but cannot establish the hardware 60 fps target or monitor synchronization. See the project's README for local hardware checks.

Later milestones remain in the [roadmap](../PLAN.md); the counter was originally authored directly in Zig and moved to `.jui` in [M5](markup.md).

## Verification

The native smoke test covers resize and relayout, hover and press feedback, click/keyboard activation, focus order, and disabled Reset at zero. The renderer golden exercises the triangle, texture orientation, rounded borders, soft shadows, and clipping. The layout tests include both adapted zafi regressions and generated CSS cases from a pinned Taffy version. The dense demo has a separate benchmark mode; it is not a hardware-performance CI gate.
