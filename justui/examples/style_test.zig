const std = @import("std");
const justui = @import("justui");

test "all example class attributes resolve at comptime" {
    checkStyles("Counter.jui", @embedFile("counter/Counter.jui"));
    checkStyles("Dashboard.jui", @embedFile("dashboard/Dashboard.jui"));
}

fn checkStyles(comptime file: []const u8, comptime markup: []const u8) void {
    comptime {
        @setEvalBranchQuota(300_000);
        const prefix = " class=\"";
        var cursor: usize = 0;
        var found = false;
        while (std.mem.indexOfPos(u8, markup, cursor, prefix)) |offset| {
            const start = offset + prefix.len;
            const end = std.mem.indexOfScalarPos(u8, markup, start, '"') orelse
                @compileError(file ++ ": unterminated class attribute");
            const position = justui.markup.position(markup, start);
            _ = justui.style.resolveComptimeAt(markup[start..end], .{}, .{}, .{
                .file = file,
                .line = position.line,
                .column = position.column,
            });
            found = true;
            cursor = end + 1;
        }
        if (!found) @compileError(file ++ " should exercise comptime style resolution");
    }
}
