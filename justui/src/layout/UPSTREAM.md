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
