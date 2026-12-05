# M7: grid layout

The dashboard uses grid to place cards across equal-width columns. Flex and grid use the same layout tree, so a card can use flex even when its parent uses grid.

- Use `grid` to select grid layout, `grid-cols-N` for N equal tracks, and `col-span-N` on a child. Column and span utilities accept integers from 1 to 64. `gap-*` applies between both columns and rows; padding belongs to the container, not the tracks.
- `grid-cols-N` behaves like `repeat(N, minmax(0, 1fr))`: subtract the column gaps and distribute the remaining width equally. Column spans cover the intervening gaps.
- Placement is sparse, row-major, and follows source order. When a span does not fit, it starts the next row; later items do not backfill holes.
- Auto rows start at the largest item contribution in that row. The layout computes actual child boxes before recursing into a nested flex or grid container.

The algorithm is a subset of zafi/Taffy, not the complete CSS Grid specification. Named lines/areas, dense filling, explicit placement lines, row spans, and subgrid are outside this milestone.

The Zig tests exercise actual generated upstream cases as well as markup-to-layout integration. The native dashboard test checks card placement before and after resizing, plus interaction with a grid-contained control. Run `zig build run-dashboard` from the justui directory.
