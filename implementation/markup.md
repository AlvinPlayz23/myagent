# M5: runtime .jui markup

The counter now reads its UI from a separate markup file. Zig still owns all state and behavior.

- The parser produces a preorder tree with byte spans and borrowed source offsets. A prepared program resolves the parsed tree to view options, bound Zig functions, and text parts once, before the window opens.
- Bindings are names registered in compiled Zig. Text readers borrow state, flags return booleans, and actions receive mutable state. Binding results are rendered as text, not reparsed as markup. Stable element IDs preserve focus across redraws.
- M5 used an example-local class allowlist. [M6](style.md) replaced it with a shared Tailwind resolver without changing the markup syntax.
- The build installs the example markup beside the binary; the run step passes the source file directly. Alternate files can be loaded by path without rebuilding. Watching the file and parsing it at comptime are later milestones.

Verify with the commands in [the project README](../justui/README.md). Regression tests cover malformed markup and binding spans, re-rendering after an action, and native mouse, keyboard, and resize behavior. A native test launches the same executable with alternate markup and verifies that malformed input reports a file, line, and column without a display.
