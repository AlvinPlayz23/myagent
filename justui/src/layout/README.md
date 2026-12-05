# Layout subset

`layout.zig` is a standalone, std-only flexbox and grid core for the UI tree builder.
Use `Node{ .style, .children, .intrinsic }` with child indices into one flat
slice, and call `compute(allocator, nodes, root, viewport, out)`. `out` must
have at least one `Rect` per input node; every reachable node gets an absolute
rectangle. An auto-sized root fills the viewport. Unreachable entries are
zeroed.

The flexbox subset includes row/column and reverse main axes; greedy
wrapping; px and fractional-percent dimensions; min/max sizes; intrinsic leaf
sizes; flex grow/shrink/basis with min/max clamping; uniform gap; four-sided
padding; main-axis justification; item alignment; and line alignment. Sizes
are padding-inclusive outer sizes, and percent values are fractions (`0.5` is
50%). Flex items shrink by default. Invalid dimensions, cyclic trees, repeated
children, and short output buffers return errors.

This is intentionally not complete CSS flexbox: margins/auto margins, order,
absolute positioning, baseline alignment, per-axis gaps, wrap-reverse,
intrinsic min-content constraints, and text measurement are not implemented.
Wrapping is greedy, and reverse direction reverses items within each line but
does not reverse line order. The engine computes only the selected root's tree.

`fixtures.zig` is the small executable runner for selected named zafi/Taffy
flex regression cases and local edge cases. Provenance and the upstream MIT
notice are in `UPSTREAM.md`.

Set `Style.display = .grid` to select grid. Its equal-width column template,
column spans, auto-placement, row sizing, and current limits are documented
in [the M7 implementation notes](../../../implementation/grid.md).
