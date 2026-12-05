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
        var previous_start: usize = 0;
        var origin: justui.markup.Position = .{ .line = 1, .column = 1 };
        while (std.mem.indexOfPos(u8, markup, cursor, prefix)) |offset| {
            const start = offset + prefix.len;
            const end = std.mem.indexOfScalarPos(u8, markup, start, '"') orelse
                @compileError(file ++ ": unterminated class attribute");
            const delta = justui.markup.position(markup[previous_start..start], start - previous_start);
            origin = .{
                .line = origin.line + delta.line - 1,
                .column = if (delta.line == 1) origin.column + delta.column - 1 else delta.column,
            };
            _ = justui.style.resolveComptimeAt(markup[start..end], .{}, .{}, .{
                .file = file,
                .line = origin.line,
                .column = origin.column,
            });
            previous_start = start;
            cursor = end + 1;
        }
        if (previous_start == 0) @compileError(file ++ " should exercise comptime style resolution");
    }
}
