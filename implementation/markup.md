# M5: runtime .jui markup

The counter now reads its UI from a separate markup file. Zig still owns all state and behavior.

- The parser produces a preorder tree with byte spans and borrowed source offsets. A prepared program resolves the parsed tree to view options, bound Zig functions, and text parts once, before the window opens.
- Bindings are names registered in compiled Zig. Text readers borrow state, flags return booleans, and actions receive mutable state. Binding results are rendered as text, not reparsed as markup. Stable element IDs preserve focus across redraws.
- The engine passes individual class tokens to an injected resolver. The counter supplies a limited allowlist rather than implementing Tailwind in the parser. A later resolver can replace it without changing the syntax or the view API.
- The build installs the example markup beside the binary; the run step passes the source file directly. Alternate files can be loaded by path without rebuilding. Watching the file and parsing it at comptime are later milestones.

Verify with the commands in [the project README](../justui/README.md). Regression tests cover malformed markup and binding spans, re-rendering after an action, and native mouse, keyboard, and resize behavior. A native test launches the same executable with alternate markup and verifies that malformed input reports a file, line, and column without a display.
