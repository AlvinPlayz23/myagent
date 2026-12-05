# Upstream fixture provenance

The selected reference cases come from zafi's inline flexbox tests at
[`src/compute/flexbox.zig`](https://github.com/Addonay/zafi/blob/4ea7e55534f89cb546465098f69496a6dd752729/src/compute/flexbox.zig),
revision `4ea7e55534f89cb546465098f69496a6dd752729` (MIT). The local
`fixtures.zig` runner independently expresses expected rectangles for these
named cases:

- `flex wrap creates independent cross-axis lines`
- `flex distributed justification expands inter-item gaps`
- `flexing freezes max violations and redistributes remaining space`
- `flex reverse direction and auto margins use main-axis free space` (the
  reverse-direction assertions only; auto margins are not implemented)
- `flex child layout receives used size for percentage descendants`

These are adapted behavioral checks, not copies of zafi's test implementation.
The MIT license notice for the referenced zafi/Taffy source is reproduced
below.

## Generated CSS conformance cases

Additional cases are adapted from Taffy's generated flex tests and their
source CSS fixtures at v0.7.7, pinned to commit
[`38c99d9452109f739a5ecebeeba423cacd3a703d`](https://github.com/DioxusLabs/taffy/tree/38c99d9452109f739a5ecebeeba423cacd3a703d).
The expected rectangle values below are the assertions from the generated
Rust tests under `tests/generated/flex/`; each fixture's CSS is under
`test_fixtures/flex/`. Local adapted checks live in `taffy_generated.zig`.

| Fixture / generated test | CSS behavior checked | Expected child rectangles (x, y, width, height) |
| --- | --- | --- |
| `align_items_center` | 100px square row container; 10px square child; centered cross-axis | `(0, 45, 10, 10)` |
| `align_items_flex_start` | cross-axis start alignment | `(0, 0, 10, 10)` |
| `align_items_flex_end` | cross-axis end alignment | `(0, 90, 10, 10)` |
| `align_items_stretch` | auto cross-size child stretches; 10px main size | `(0, 0, 10, 100)` |
| `align_self_center` | child overrides default stretch with centered alignment | `(0, 45, 10, 10)` |
| `flex_basis_and_main_dimen_set_when_flexing` | 10px basis plus equal growth in a 100px row | `(0, 0, 50, 50)`, `(50, 0, 50, 50)` |

The expected values are adapted, not copied generated Rust test code. They
avoid unsupported margins, absolute positioning, text measurement, and
browser-specific behavior. Taffy is MIT-licensed; its repository license is
available at [`LICENSE.md`](https://github.com/DioxusLabs/taffy/blob/38c99d9452109f739a5ecebeeba423cacd3a703d/LICENSE.md).

## Generated Grid conformance cases

The Grid runner adapts generated Taffy v0.7.7 cases and their CSS fixtures at
the same pinned commit, [`38c99d9452109f739a5ecebeeba423cacd3a703d`](https://github.com/DioxusLabs/taffy/tree/38c99d9452109f739a5ecebeeba423cacd3a703d).
Sources are under `tests/generated/grid/` and `test_fixtures/grid/`; local
checks are in `grid_fixtures.zig`. Every local assertion checks the root and
every child rectangle, rather than only the nodes selected by the upstream
test.

| Generated fixture | Behavior and adaptation | Expected local child rectangles `(x, y, width, height)` |
| --- | --- | --- |
| `grid_basic` | Nine items auto-place in a 120px square. The source's three fixed 40px columns/rows are represented by three equal fractional columns and content-sized implicit rows; the used geometry is unchanged. | Nine 40px squares, row-major at x/y `0`, `40`, `80`. |
| `grid_gap` | Three equal columns and 40px gaps in a 200px square. The fixed 40px source tracks become equal fractional columns and implicit auto rows; `(200 - 2×40) / 3 = 40` preserves the cell sizes. | Nine 40px squares, row-major at x/y `0`, `80`, `160`. |
| `grid_basic_with_padding` | Retains Taffy's 40px tracks and asymmetric padding (top/right/bottom/left `10/20/30/40`). The local fixture makes the source's auto-sized 180×160 used container explicit and uses equal fractional columns. | Nine 40px squares; x `40`, `80`, `120`, y `10`, `50`, `90`. |
| `grid_align_items_sized_center` | Checks the first 20px square from the source case in its 40px first cell; the other explicitly placed source item is omitted because row placement is outside this API. | `(0, 10, 20, 20)`. |
| `grid_align_self_sized_all` | Preserves the source's eight auto-placed 20px/60px items and start/end/center/stretch self-alignment in 40px tracks. | `(0,0,20,20)`, `(40,0,60,60)`, `(80,20,20,20)`, `(0,20,60,60)`, `(40,50,20,20)`, `(80,30,60,60)`, `(0,80,20,20)`, `(40,80,60,60)`. |
| `grid_fr_span_2_proportion` | Keeps the source's weighted `1fr 2fr` columns, two 40px rows, and 60px item spanning both columns. The source's computed 60×80 root size is explicit locally. | `(0,0,60,40)`, `(0,40,20,40)`, `(20,40,40,40)`. |
| `grid_percent_item_inside_stretch_item` | Preserves nested one-column grids with a 50%-width descendant in a 100px square parent. | Intermediate `(0,0,100,100)`; descendant `(0,0,50,100)`. |
| `grid_auto_rows` | Partial adaptation only: Taffy's cyclic `grid-auto-rows` values and negative row start are unsupported. The local case instead checks intrinsic-sized implicit rows and auto-placement using `Node.intrinsic` and start alignment on both axes. | With a 120×100 root, row 1 is at y `0` and row 2 at y `52.5`; child sizes remain `(10,20)`, `(30,30)`, `(15,10)`, `(20,25)`. |

These are behavioral adaptations, not copied Rust tests. Fixed-track geometry
is used where it can be represented exactly; generated cases requiring named
lines, explicit row placement, repeated auto-track patterns, text measurement,
or other unsupported CSS behavior are excluded or explicitly reduced to the
supported behavior above. The span case uses the core's explicit `GridTrack`
list; the equal-column cases exercise the `grid_columns` shorthand. The zafi
grid implementation at
[`src/compute/grid/`](https://github.com/Addonay/zafi/tree/4ea7e55534f89cb546465098f69496a6dd752729/src/compute/grid)
at revision `4ea7e55534f89cb546465098f69496a6dd752729` is a reference for
placement and implicit-row behavior, not a source of copied expected values.
Taffy and zafi are MIT-licensed; Taffy's license is available at
[`LICENSE.md`](https://github.com/DioxusLabs/taffy/blob/38c99d9452109f739a5ecebeeba423cacd3a703d/LICENSE.md),
and the notice below applies to the zafi-derived reference.

## Zafi license notice

MIT License

Copyright (c) 2026 zafi contributors

This software is a Zig port of Taffy, which is distributed under the MIT
License: Copyright (c) 2018 Visly Inc., Copyright (c) 2026 Taffy Authors.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
