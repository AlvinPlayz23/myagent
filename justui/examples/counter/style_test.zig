const std = @import("std");
const justui = @import("justui");

test "all counter class attributes resolve at comptime" {
    comptime {
        @setEvalBranchQuota(300_000);
        const markup = @embedFile("Counter.jui");
        const prefix = " class=\"";
        var cursor: usize = 0;
        var found = false;
        while (std.mem.indexOfPos(u8, markup, cursor, prefix)) |offset| {
            const start = offset + prefix.len;
            const end = std.mem.indexOfScalarPos(u8, markup, start, '"') orelse
                @compileError("unterminated class attribute in Counter.jui");
            const position = justui.markup.position(markup, start);
            _ = justui.style.resolveComptimeAt(markup[start..end], .{}, .{}, .{
                .file = "Counter.jui",
                .line = position.line,
                .column = position.column,
            });
            found = true;
            cursor = end + 1;
        }
        if (!found) @compileError("Counter.jui should exercise comptime resolution");
    }
}
