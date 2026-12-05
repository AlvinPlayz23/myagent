# M7: grid layout

The dashboard uses grid to place cards across equal-width columns. Flex and grid use the same layout tree, so a card can use flex even when its parent uses grid.

- Use `grid` to select grid layout, `grid-cols-N` for N equal tracks, and `col-span-N` on a child. Column and span utilities accept integers from 1 to 64. `gap-*` applies between both columns and rows; padding belongs to the container, not the tracks.
- `grid-cols-N` behaves like `repeat(N, minmax(0, 1fr))`: subtract the column gaps and distribute the remaining width equally. Column spans cover the intervening gaps.
- Placement is sparse, row-major, and follows source order. When a span does not fit, it starts the next row; later items do not backfill holes. A span must fit within the parent’s defined column count; the engine does not add implicit columns.
- Auto rows start at the largest item contribution in that row. The layout computes actual child boxes before recursing into a nested flex or grid container. Use `items-*` / `self-*` for vertical alignment and `justify-items-*` / `justify-self-*` for horizontal alignment.

From Zig, set `Style.grid_column_tracks` and `Style.grid_row_tracks` to explicit slices of `layout.GridTrack`. A `.px` track has a fixed size; a `.fr` track receives a weighted share of the space left after fixed tracks and gaps. The explicit column list replaces `grid_columns`; extra rows are intrinsic. The slices must remain valid during layout.

The implementation adapts [zafi’s sparse placement cursor](https://github.com/Addonay/zafi/blob/4ea7e55534f89cb546465098f69496a6dd752729/src/compute/grid/placement.zig) and the definite-space, zero-minimum fraction calculation in [Taffy’s track sizing](https://github.com/DioxusLabs/taffy/blob/38c99d9452109f739a5ecebeeba423cacd3a703d/src/compute/grid/track_sizing.rs). It is not complete CSS Grid: named lines and areas, dense filling, explicit placement lines, row spans, intrinsic column track sizing, and subgrid are outside this milestone.

The Zig tests exercise selected and attributed [Taffy fixture adaptations](../justui/src/layout/UPSTREAM.md#generated-grid-conformance-cases) as well as markup-to-layout integration. The native dashboard test checks card placement before and after resizing, plus interaction with a grid-contained control. Run `zig build run-dashboard` from the justui directory.
