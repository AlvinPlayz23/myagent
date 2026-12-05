const style = @import("justui").style;

test "misspelled utilities fail comptime resolution" {
    _ = style.resolveComptimeAt("p-4\n  hover:bg-blu-500", .{}, .{}, .{ .file = "Example.jui", .line = 5, .column = 8 });
}
