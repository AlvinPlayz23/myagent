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
