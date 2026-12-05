const std = @import("std");
const ui = @import("../view.zig");
const source = @import("../source.zig");
const themed = @import("theme.zig");
const utilities = @import("utilities.zig");
const visual = @import("visual.zig");

pub const Theme = themed.Theme;
pub const default_theme = themed.default;
pub const Diagnostic = struct { start: usize, end: usize, message: []const u8 };
pub const Origin = struct { file: []const u8, line: usize = 1, column: usize = 1 };

/// Resolves a space-separated class list without allocating. Relative byte
/// offsets let markup add the start offset of the class attribute.
pub fn resolve(classes: []const u8, theme: Theme, base: ui.Options, diagnostic: *?Diagnostic) error{InvalidClass}!ui.Options {
    diagnostic.* = null;
    var options = base;
    var base_border_width = false;
    var base_border_color = false;
    var tokens = std.mem.tokenizeAny(u8, classes, " \t\r\n\x0c");
    while (tokens.next()) |token| {
        const start = tokens.index - token.len;
        const colon = std.mem.indexOfScalar(u8, token, ':');
        if (colon) |split| {
            const name = token[0..split];
            const variant = if (std.mem.eql(u8, name, "hover"))
                &options.variants.hover
            else if (std.mem.eql(u8, name, "focus"))
                &options.variants.focus
            else if (std.mem.eql(u8, name, "disabled"))
                &options.variants.disabled
            else
                return invalid(diagnostic, start, token.len, "unsupported state variant");
            var value: ui.Options = .{};
            const applied = utilities.apply(token[split + 1 ..], &theme, &value) orelse
                return invalid(diagnostic, start, token.len, "unknown class");
            if (applied == .layout)
                return invalid(diagnostic, start, token.len, "state variants support only paint, text color, and opacity");
            capture(variant, applied, value);
        } else {
            const applied = utilities.apply(token, &theme, &options) orelse
                return invalid(diagnostic, start, token.len, "unknown class");
            base_border_width = base_border_width or applied == .border_width;
            base_border_color = base_border_color or applied == .border_color;
        }
    }
    const has_border_width = base_border_width or options.variants.hover.border_width != null or
        options.variants.focus.border_width != null or options.variants.disabled.border_width != null;
    if (has_border_width and !base_border_color and options.paint.border_color.a == 0)
        options.paint.border_color = options.text_color;
    return options;
}

/// Resolves utility classes at compile time. No class parsing is retained for
/// options produced entirely through this entry point.
pub fn resolveComptime(comptime classes: []const u8, comptime theme: Theme, comptime base: ui.Options) ui.Options {
    return resolveComptimeAt(classes, theme, base, .{ .file = "class list" });
}

pub fn resolveComptimeAt(comptime classes: []const u8, comptime theme: Theme, comptime base: ui.Options, comptime origin: Origin) ui.Options {
    return comptime blk: {
        @setEvalBranchQuota(100_000);
        var diagnostic: ?Diagnostic = null;
        break :blk resolve(classes, theme, base, &diagnostic) catch {
            const issue = diagnostic.?;
            const point = source.position(classes, issue.start);
            @compileError(std.fmt.comptimePrint("{s}:{d}:{d}: {s}: '{s}'", .{
                origin.file,
                origin.line + point.line - 1,
                if (point.line == 1) origin.column + point.column - 1 else point.column,
                issue.message,
                classes[issue.start..issue.end],
            }));
        };
    };
}

fn capture(patch: *visual.Patch, applied: utilities.Applied, options: ui.Options) void {
    switch (applied) {
        .layout => unreachable,
        .fill => patch.fill = options.paint.fill,
        .radius => patch.radius = options.paint.radius,
        .border_width => patch.border_width = options.paint.border_width,
        .border_color => patch.border_color = options.paint.border_color,
        .shadow => {
            patch.shadow = options.paint.shadow;
            patch.clears_shadow = options.paint.shadow == null;
        },
        .text_color => patch.text_color = options.text_color,
        .opacity => patch.opacity = options.opacity,
    }
}

fn invalid(diagnostic: *?Diagnostic, start: usize, length: usize, message: []const u8) error{InvalidClass} {
    diagnostic.* = .{ .start = start, .end = start + length, .message = message };
    return error.InvalidClass;
}

test "runtime and comptime resolve the same styles and narrow state patches" {
    const classes = "flex-row w-1/2 px-4 text-xl font-bold bg-zinc-900 border " ++
        "hover:bg-blue-500 hover:bg-blue-400 focus:border-2 disabled:opacity-40 focus:shadow-none";
    const static = resolveComptime(classes, default_theme, .{});
    var diagnostic: ?Diagnostic = null;
    const dynamic = try resolve(classes, default_theme, .{}, &diagnostic);
    try std.testing.expectEqualDeep(static, dynamic);
    try std.testing.expectEqual(.row, dynamic.layout.direction);
    try std.testing.expectEqual(@as(f32, 0.5), dynamic.layout.width.percent);
    try std.testing.expectEqual(@as(f32, 16), dynamic.layout.padding.left);
    try std.testing.expectEqual(.bold, dynamic.font_weight);
    try std.testing.expectEqual(ui.Color.rgb(0x18181b), dynamic.paint.fill);
    try std.testing.expectEqual(ui.Color.rgb(0x60a5fa), dynamic.variants.hover.fill.?);
    try std.testing.expectEqual(@as(f32, 2), dynamic.variants.focus.border_width.?);
    try std.testing.expect(dynamic.variants.focus.clears_shadow);
    try std.testing.expectEqual(@as(f32, 0.4), dynamic.variants.disabled.opacity.?);
    try std.testing.expectEqual(ui.Color.rgb(0xffffff), dynamic.paint.border_color);
    try std.testing.expectEqual(@as(?Diagnostic, null), diagnostic);
}

test "invalid classes identify only the offending token including its variant" {
    const Case = struct { classes: []const u8, token: []const u8, message: []const u8 };
    const cases = [_]Case{
        .{ .classes = "p-4 \n hover:bg-typo p-6", .token = "hover:bg-typo", .message = "unknown class" },
        .{ .classes = "p-4 md:p-6", .token = "md:p-6", .message = "unsupported state variant" },
        .{ .classes = "bg-white focus:w-1/2", .token = "focus:w-1/2", .message = "state variants support only paint, text color, and opacity" },
    };
    for (cases) |case| {
        var diagnostic: ?Diagnostic = null;
        try std.testing.expectError(error.InvalidClass, resolve(case.classes, default_theme, .{}, &diagnostic));
        const issue = diagnostic.?;
        try std.testing.expectEqualStrings(case.token, case.classes[issue.start..issue.end]);
        try std.testing.expectEqualStrings(case.message, issue.message);
    }
}

test "grid utilities resolve on the same runtime and comptime path" {
    const classes = "grid grid-cols-3 col-span-2 gap-4 items-start justify-items-center justify-self-end";
    const static = resolveComptime(classes, default_theme, .{});
    var diagnostic: ?Diagnostic = null;
    const dynamic = try resolve(classes, default_theme, .{}, &diagnostic);
    try std.testing.expectEqualDeep(static, dynamic);
    try std.testing.expectEqual(.grid, dynamic.layout.display);
    try std.testing.expectEqual(@as(u16, 3), dynamic.layout.grid_columns);
    try std.testing.expectEqual(@as(u16, 2), dynamic.layout.grid_column_span);
    try std.testing.expectEqual(@as(f32, 16), dynamic.layout.gap);
    try std.testing.expectEqual(.start, dynamic.layout.align_items);
    try std.testing.expectEqual(.center, dynamic.layout.justify_items);
    try std.testing.expectEqual(.end, dynamic.layout.justify_self.?);
    try std.testing.expectEqual(.flex, resolveComptime("grid flex", default_theme, .{}).layout.display);
    for ([_][]const u8{ "grid-cols-0", "grid-cols-65", "grid-cols-1.5", "col-span--1", "col-span-1_0", "col-span-full", "hover:grid" }) |token| {
        try std.testing.expectError(error.InvalidClass, resolve(token, default_theme, .{}, &diagnostic));
        try std.testing.expectEqualStrings(token, token[diagnostic.?.start..diagnostic.?.end]);
    }
}
