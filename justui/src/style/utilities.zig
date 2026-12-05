const std = @import("std");
const ui = @import("../view.zig");
const layout = @import("../layout/layout.zig");
const render = @import("../render/renderer.zig");
const themed = @import("theme.zig");

pub const Theme = themed.Theme;

pub const Applied = enum {
    layout,
    fill,
    radius,
    border_width,
    border_color,
    shadow,
    text_color,
    opacity,
};

pub fn apply(token: []const u8, theme: *const Theme, options: *ui.Options) ?Applied {
    if (std.mem.eql(u8, token, "flex") or std.mem.eql(u8, token, "inline-flex")) {
        options.layout.display = .flex;
        return .layout;
    }
    if (std.mem.eql(u8, token, "grid")) {
        options.layout.display = .grid;
        return .layout;
    }
    if (after(token, "grid-cols-")) |count| {
        options.layout.grid_columns = gridCount(count) orelse return null;
        options.layout.grid_column_tracks = &.{};
        return .layout;
    }
    if (after(token, "col-span-")) |count| {
        options.layout.grid_column_span = gridCount(count) orelse return null;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-row")) {
        options.layout.direction = .row;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-col")) {
        options.layout.direction = .column;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-row-reverse")) {
        options.layout.direction = .row_reverse;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-col-reverse")) {
        options.layout.direction = .column_reverse;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-wrap")) {
        options.layout.wrap = .wrap;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-nowrap")) {
        options.layout.wrap = .nowrap;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-1")) {
        options.layout.flex_grow = 1;
        options.layout.flex_shrink = 1;
        options.layout.flex_basis = .{ .px = 0 };
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-auto")) {
        options.layout.flex_grow = 1;
        options.layout.flex_shrink = 1;
        options.layout.flex_basis = .auto;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-initial")) {
        options.layout.flex_grow = 0;
        options.layout.flex_shrink = 1;
        options.layout.flex_basis = .auto;
        return .layout;
    }
    if (std.mem.eql(u8, token, "flex-none")) {
        options.layout.flex_grow = 0;
        options.layout.flex_shrink = 0;
        options.layout.flex_basis = .auto;
        return .layout;
    }
    if (std.mem.eql(u8, token, "grow")) {
        options.layout.flex_grow = 1;
        return .layout;
    }
    if (std.mem.eql(u8, token, "grow-0")) {
        options.layout.flex_grow = 0;
        return .layout;
    }
    if (std.mem.eql(u8, token, "shrink")) {
        options.layout.flex_shrink = 1;
        return .layout;
    }
    if (std.mem.eql(u8, token, "shrink-0")) {
        options.layout.flex_shrink = 0;
        return .layout;
    }

    if (applyAlignment(token, options)) return .layout;
    if (applyTextStyle(token, theme, options)) |result| return result;
    if (applySpacing(token, theme, options)) |result| return result;
    if (applySize(token, theme, options)) return .layout;

    if (std.mem.eql(u8, token, "border")) {
        options.paint.border_width = 1;
        return .border_width;
    }
    if (after(token, "border-")) |value| {
        if (borderWidth(value)) |width| {
            options.paint.border_width = width;
            return .border_width;
        }
        if (color(value, theme)) |resolved| {
            options.paint.border_color = resolved;
            return .border_color;
        }
    }

    if (std.mem.eql(u8, token, "rounded")) {
        options.paint.radius = 4;
        return .radius;
    }
    if (after(token, "rounded-")) |value| {
        if (radius(value)) |radius_value| {
            options.paint.radius = radius_value;
            return .radius;
        }
    }

    if (std.mem.eql(u8, token, "shadow")) {
        options.paint.shadow = .{ .color = ui.Color.rgba(0x000000, 0.1), .blur = 3, .offset_y = 1 };
        return .shadow;
    }
    if (after(token, "shadow-")) |value| {
        if (shadow(value)) |value_shadow| {
            options.paint.shadow = value_shadow;
            return .shadow;
        }
        if (std.mem.eql(u8, value, "none")) {
            options.paint.shadow = null;
            return .shadow;
        }
    }

    if (after(token, "bg-")) |value| {
        if (color(value, theme)) |resolved| {
            options.paint.fill = resolved;
            return .fill;
        }
    }
    if (after(token, "opacity-")) |value| {
        if (opacity(value)) |alpha| {
            options.opacity = alpha;
            return .opacity;
        }
    }
    return null;
}

fn gridCount(value: []const u8) ?u16 {
    if (value.len == 0) return null;
    for (value) |c| {
        if (!std.ascii.isDigit(c)) return null;
    }
    const count = std.fmt.parseInt(u16, value, 10) catch return null;
    if (count == 0 or count > layout.max_grid_columns) return null;
    return count;
}

fn applyAlignment(token: []const u8, options: *ui.Options) bool {
    if (after(token, "justify-items-")) |value| {
        options.layout.justify_items = std.meta.stringToEnum(layout.Align, value) orelse return false;
        return true;
    }
    if (after(token, "justify-self-")) |value| {
        options.layout.justify_self = if (std.mem.eql(u8, value, "auto"))
            null
        else
            std.meta.stringToEnum(layout.Align, value) orelse return false;
        return true;
    }
    if (std.mem.eql(u8, token, "items-start")) {
        options.layout.align_items = .start;
    } else if (std.mem.eql(u8, token, "items-center")) {
        options.layout.align_items = .center;
    } else if (std.mem.eql(u8, token, "items-end")) {
        options.layout.align_items = .end;
    } else if (std.mem.eql(u8, token, "items-stretch")) {
        options.layout.align_items = .stretch;
    } else if (std.mem.eql(u8, token, "justify-start")) {
        options.layout.justify_content = .start;
    } else if (std.mem.eql(u8, token, "justify-center")) {
        options.layout.justify_content = .center;
    } else if (std.mem.eql(u8, token, "justify-end")) {
        options.layout.justify_content = .end;
    } else if (std.mem.eql(u8, token, "justify-between")) {
        options.layout.justify_content = .space_between;
    } else if (std.mem.eql(u8, token, "justify-around")) {
        options.layout.justify_content = .space_around;
    } else if (std.mem.eql(u8, token, "justify-evenly")) {
        options.layout.justify_content = .space_evenly;
    } else if (std.mem.eql(u8, token, "content-start")) {
        options.layout.align_content = .start;
    } else if (std.mem.eql(u8, token, "content-center")) {
        options.layout.align_content = .center;
    } else if (std.mem.eql(u8, token, "content-end")) {
        options.layout.align_content = .end;
    } else if (std.mem.eql(u8, token, "content-between")) {
        options.layout.align_content = .space_between;
    } else if (std.mem.eql(u8, token, "content-around")) {
        options.layout.align_content = .space_around;
    } else if (std.mem.eql(u8, token, "content-evenly")) {
        options.layout.align_content = .space_evenly;
    } else if (std.mem.eql(u8, token, "content-stretch")) {
        options.layout.align_content = .stretch;
    } else if (std.mem.eql(u8, token, "self-auto")) {
        options.layout.align_self = null;
    } else if (std.mem.eql(u8, token, "self-start")) {
        options.layout.align_self = .start;
    } else if (std.mem.eql(u8, token, "self-center")) {
        options.layout.align_self = .center;
    } else if (std.mem.eql(u8, token, "self-end")) {
        options.layout.align_self = .end;
    } else if (std.mem.eql(u8, token, "self-stretch")) {
        options.layout.align_self = .stretch;
    } else {
        return false;
    }
    return true;
}

fn applyTextStyle(token: []const u8, theme: *const Theme, options: *ui.Options) ?Applied {
    if (std.mem.eql(u8, token, "font-normal")) {
        options.font_weight = .normal;
        return .layout;
    }
    if (std.mem.eql(u8, token, "font-bold")) {
        options.font_weight = .bold;
        return .layout;
    }
    if (std.mem.eql(u8, token, "text-left") or std.mem.eql(u8, token, "text-start")) {
        options.text_align = .left;
        return .layout;
    }
    if (std.mem.eql(u8, token, "text-center")) {
        options.text_align = .center;
        return .layout;
    }
    if (std.mem.eql(u8, token, "text-right") or std.mem.eql(u8, token, "text-end")) {
        options.text_align = .right;
        return .layout;
    }
    if (after(token, "text-")) |value| {
        if (color(value, theme)) |resolved| {
            options.text_color = resolved;
            return .text_color;
        }
        if (textSize(value)) |font_size| {
            options.font_size = font_size;
            return .layout;
        }
    }
    return null;
}

fn applySpacing(token: []const u8, theme: *const Theme, options: *ui.Options) ?Applied {
    const Property = enum { all, horizontal, vertical, top, right, bottom, left, gap };
    const prefixes = [_]struct { prefix: []const u8, property: Property }{
        .{ .prefix = "p-", .property = .all },
        .{ .prefix = "px-", .property = .horizontal },
        .{ .prefix = "py-", .property = .vertical },
        .{ .prefix = "pt-", .property = .top },
        .{ .prefix = "pr-", .property = .right },
        .{ .prefix = "pb-", .property = .bottom },
        .{ .prefix = "pl-", .property = .left },
        .{ .prefix = "gap-", .property = .gap },
    };
    for (prefixes) |entry| {
        if (after(token, entry.prefix)) |value| {
            const amount = spacing(value, theme) orelse return null;
            switch (entry.property) {
                .all => options.layout.padding = .{ .top = amount, .right = amount, .bottom = amount, .left = amount },
                .horizontal => {
                    options.layout.padding.left = amount;
                    options.layout.padding.right = amount;
                },
                .vertical => {
                    options.layout.padding.top = amount;
                    options.layout.padding.bottom = amount;
                },
                .top => options.layout.padding.top = amount,
                .right => options.layout.padding.right = amount,
                .bottom => options.layout.padding.bottom = amount,
                .left => options.layout.padding.left = amount,
                .gap => options.layout.gap = amount,
            }
            return .layout;
        }
    }
    return null;
}

fn applySize(token: []const u8, theme: *const Theme, options: *ui.Options) bool {
    const Property = enum { width, height, min_width, min_height, max_width, max_height };
    const prefixes = [_]struct { prefix: []const u8, property: Property }{
        .{ .prefix = "min-w-", .property = .min_width },
        .{ .prefix = "min-h-", .property = .min_height },
        .{ .prefix = "max-w-", .property = .max_width },
        .{ .prefix = "max-h-", .property = .max_height },
        .{ .prefix = "w-", .property = .width },
        .{ .prefix = "h-", .property = .height },
    };
    for (prefixes) |entry| {
        if (after(token, entry.prefix)) |value| {
            const dimension = size(value, theme) orelse return false;
            switch (entry.property) {
                .width => options.layout.width = dimension,
                .height => options.layout.height = dimension,
                .min_width => options.layout.min_width = dimension,
                .min_height => options.layout.min_height = dimension,
                .max_width => options.layout.max_width = dimension,
                .max_height => options.layout.max_height = dimension,
            }
            return true;
        }
    }
    return false;
}

fn spacing(value: []const u8, theme: *const Theme) ?f32 {
    if (bracketValue(value)) |arbitrary| {
        const amount = parsePx(arbitrary) orelse return null;
        if (amount < 0) return null;
        return amount;
    }
    if (theme.spacing(value)) |amount| {
        if (std.math.isFinite(amount) and amount >= 0) return amount;
        return null;
    }
    if (std.mem.eql(u8, value, "0")) return 0;
    return null;
}

fn size(value: []const u8, theme: *const Theme) ?layout.Dimension {
    if (std.mem.eql(u8, value, "auto")) return .auto;
    if (std.mem.eql(u8, value, "full") or std.mem.eql(u8, value, "screen")) return .{ .percent = 1 };
    if (bracketValue(value)) |arbitrary| {
        const amount = parsePx(arbitrary) orelse return null;
        if (amount < 0) return null;
        return .{ .px = amount };
    }
    if (fraction(value)) |amount| return .{ .percent = amount };
    if (theme.spacing(value)) |amount| {
        if (std.math.isFinite(amount) and amount >= 0) return .{ .px = amount };
        return null;
    }
    if (std.mem.eql(u8, value, "0")) return .{ .px = 0 };
    return null;
}

fn fraction(value: []const u8) ?f32 {
    const slash = std.mem.indexOfScalar(u8, value, '/') orelse return null;
    const numerator = std.fmt.parseInt(u32, value[0..slash], 10) catch return null;
    const denominator = std.fmt.parseInt(u32, value[slash + 1 ..], 10) catch return null;
    if (denominator == 0 or numerator == 0 or numerator > denominator) return null;
    return @as(f32, @floatFromInt(numerator)) / @as(f32, @floatFromInt(denominator));
}

fn textSize(value: []const u8) ?f32 {
    const sizes = .{
        .{ .name = "xs", .px = 12.0 },   .{ .name = "sm", .px = 14.0 },
        .{ .name = "base", .px = 16.0 }, .{ .name = "lg", .px = 18.0 },
        .{ .name = "xl", .px = 20.0 },   .{ .name = "2xl", .px = 24.0 },
        .{ .name = "3xl", .px = 30.0 },  .{ .name = "4xl", .px = 36.0 },
        .{ .name = "5xl", .px = 48.0 },  .{ .name = "6xl", .px = 60.0 },
        .{ .name = "7xl", .px = 72.0 },  .{ .name = "8xl", .px = 96.0 },
        .{ .name = "9xl", .px = 128.0 },
    };
    inline for (sizes) |entry| {
        if (std.mem.eql(u8, value, entry.name)) return entry.px;
    }
    if (bracketValue(value)) |arbitrary| {
        const amount = parsePx(arbitrary) orelse return null;
        if (amount > 0) return amount;
    }
    return null;
}

fn borderWidth(value: []const u8) ?f32 {
    if (std.mem.eql(u8, value, "0")) return 0;
    if (std.mem.eql(u8, value, "2")) return 2;
    if (std.mem.eql(u8, value, "4")) return 4;
    if (std.mem.eql(u8, value, "8")) return 8;
    if (bracketValue(value)) |arbitrary| {
        const amount = parsePx(arbitrary) orelse return null;
        if (amount >= 0) return amount;
    }
    return null;
}

fn radius(value: []const u8) ?f32 {
    if (std.mem.eql(u8, value, "none")) return 0;
    if (std.mem.eql(u8, value, "sm")) return 2;
    if (std.mem.eql(u8, value, "md")) return 6;
    if (std.mem.eql(u8, value, "lg")) return 8;
    if (std.mem.eql(u8, value, "xl")) return 12;
    if (std.mem.eql(u8, value, "2xl")) return 16;
    if (std.mem.eql(u8, value, "3xl")) return 24;
    if (std.mem.eql(u8, value, "full")) return 9999;
    if (bracketValue(value)) |arbitrary| {
        const amount = parsePx(arbitrary) orelse return null;
        if (amount >= 0) return amount;
    }
    return null;
}

fn shadow(value: []const u8) ?render.Shadow {
    if (bracketValue(value)) |arbitrary| return arbitraryShadow(arbitrary);
    if (std.mem.eql(u8, value, "sm")) return .{ .color = ui.Color.rgba(0x000000, 0.05), .blur = 2, .offset_y = 1 };
    if (std.mem.eql(u8, value, "md")) return .{ .color = ui.Color.rgba(0x000000, 0.1), .blur = 6, .offset_y = 4 };
    if (std.mem.eql(u8, value, "lg")) return .{ .color = ui.Color.rgba(0x000000, 0.1), .blur = 15, .offset_y = 10 };
    if (std.mem.eql(u8, value, "xl")) return .{ .color = ui.Color.rgba(0x000000, 0.1), .blur = 25, .offset_y = 20 };
    if (std.mem.eql(u8, value, "2xl")) return .{ .color = ui.Color.rgba(0x000000, 0.25), .blur = 50, .offset_y = 25 };
    return null;
}

fn arbitraryShadow(value: []const u8) ?render.Shadow {
    const first = std.mem.indexOfScalar(u8, value, '_') orelse return null;
    const second_rel = std.mem.indexOfScalar(u8, value[first + 1 ..], '_') orelse return null;
    const second = first + 1 + second_rel;
    const third_rel = std.mem.indexOfScalar(u8, value[second + 1 ..], '_') orelse return null;
    const third = second + 1 + third_rel;
    const offset_x = parseCssLength(value[0..first]) orelse return null;
    const offset_y = parseCssLength(value[first + 1 .. second]) orelse return null;
    const blur = parseCssLength(value[second + 1 .. third]) orelse return null;
    if (blur < 0) return null;
    const shadow_color = parseRgba(value[third + 1 ..]) orelse return null;
    return .{ .color = shadow_color, .offset_x = offset_x, .offset_y = offset_y, .blur = blur };
}

fn parseRgba(value: []const u8) ?ui.Color {
    if (!std.mem.startsWith(u8, value, "rgba(") or value.len < 7 or value[value.len - 1] != ')') return null;
    var parts = std.mem.splitScalar(u8, value[5 .. value.len - 1], ',');
    const r = parseChannel(parts.next() orelse return null) orelse return null;
    const g = parseChannel(parts.next() orelse return null) orelse return null;
    const b = parseChannel(parts.next() orelse return null) orelse return null;
    const a = parseAlpha(parts.next() orelse return null) orelse return null;
    if (parts.next() != null) return null;
    return .{
        .r = @as(f32, @floatFromInt(r)) / 255,
        .g = @as(f32, @floatFromInt(g)) / 255,
        .b = @as(f32, @floatFromInt(b)) / 255,
        .a = a,
    };
}

fn parseChannel(value: []const u8) ?u8 {
    const trimmed = std.mem.trim(u8, value, " \t");
    return std.fmt.parseInt(u8, trimmed, 10) catch null;
}

fn parseAlpha(value: []const u8) ?f32 {
    const trimmed = std.mem.trim(u8, value, " \t");
    const result = parseFloat(trimmed) orelse return null;
    if (result < 0 or result > 1) return null;
    return result;
}

fn color(value: []const u8, theme: *const Theme) ?ui.Color {
    if (std.mem.eql(u8, value, "transparent")) return ui.Color.rgba(0x000000, 0);
    const hex = if (bracketValue(value)) |arbitrary|
        (parseHex(arbitrary) orelse return null)
    else
        (theme.color(value) orelse return null);
    return ui.Color.rgb(hex);
}

fn parseHex(value: []const u8) ?u24 {
    if (value.len == 4 and value[0] == '#') {
        const r = hexDigit(value[1]) orelse return null;
        const g = hexDigit(value[2]) orelse return null;
        const b = hexDigit(value[3]) orelse return null;
        return (@as(u24, r) * 0x1100) | (@as(u24, g) * 0x110) | (@as(u24, b) * 0x11);
    }
    if (value.len == 7 and value[0] == '#') return std.fmt.parseInt(u24, value[1..], 16) catch null;
    return null;
}

fn hexDigit(value: u8) ?u8 {
    return switch (value) {
        '0'...'9' => value - '0',
        'a'...'f' => value - 'a' + 10,
        'A'...'F' => value - 'A' + 10,
        else => null,
    };
}

fn opacity(value: []const u8) ?f32 {
    if (bracketValue(value)) |arbitrary| {
        if (std.mem.endsWith(u8, arbitrary, "%")) {
            const percent = parseFloat(arbitrary[0 .. arbitrary.len - 1]) orelse return null;
            if (percent < 0 or percent > 100) return null;
            return percent / 100;
        }
        const amount = parseFloat(arbitrary) orelse return null;
        if (amount < 0 or amount > 1) return null;
        return amount;
    }
    const percent = std.fmt.parseInt(u32, value, 10) catch return null;
    if (percent > 100) return null;
    return @as(f32, @floatFromInt(percent)) / 100;
}

fn parsePx(value: []const u8) ?f32 {
    if (!std.mem.endsWith(u8, value, "px")) return null;
    const amount = parseFloat(value[0 .. value.len - 2]) orelse return null;
    if (!std.math.isFinite(amount)) return null;
    return amount;
}

fn parseCssLength(value: []const u8) ?f32 {
    if (std.mem.eql(u8, value, "0")) return 0;
    return parsePx(value);
}

fn parseFloat(value: []const u8) ?f32 {
    const amount = std.fmt.parseFloat(f32, value) catch return null;
    if (!std.math.isFinite(amount)) return null;
    return amount;
}

fn bracketValue(value: []const u8) ?[]const u8 {
    if (value.len < 3 or value[0] != '[' or value[value.len - 1] != ']') return null;
    return value[1 .. value.len - 1];
}

fn after(value: []const u8, prefix: []const u8) ?[]const u8 {
    if (!std.mem.startsWith(u8, value, prefix)) return null;
    return value[prefix.len..];
}

test "layout utilities cover direction, alignment, spacing, and size" {
    var options: ui.Options = .{};
    try std.testing.expectEqual(Applied.layout, apply("flex-col", &themed.default, &options).?);
    try std.testing.expectEqual(.column, options.layout.direction);
    try std.testing.expectEqual(Applied.layout, apply("items-center", &themed.default, &options).?);
    try std.testing.expectEqual(.center, options.layout.align_items);
    try std.testing.expectEqual(Applied.layout, apply("justify-between", &themed.default, &options).?);
    try std.testing.expectEqual(.space_between, options.layout.justify_content);
    _ = apply("px-4", &themed.default, &options).?;
    try std.testing.expectEqual(@as(f32, 16), options.layout.padding.left);
    try std.testing.expectEqual(@as(f32, 16), options.layout.padding.right);
    _ = apply("py-[3.5px]", &themed.default, &options).?;
    try std.testing.expectEqual(@as(f32, 3.5), options.layout.padding.top);
    _ = apply("gap-3", &themed.default, &options).?;
    try std.testing.expectEqual(@as(f32, 12), options.layout.gap);
    _ = apply("w-1/2", &themed.default, &options).?;
    try std.testing.expectEqual(@as(f32, 0.5), options.layout.width.percent);
    _ = apply("max-w-[460px]", &themed.default, &options).?;
    try std.testing.expectEqual(@as(f32, 460), options.layout.max_width.px);
    _ = apply("min-h-screen", &themed.default, &options).?;
    try std.testing.expectEqual(@as(f32, 1), options.layout.min_height.percent);
}

test "visual utility categories set exactly their matching fields" {
    var options: ui.Options = .{};
    try std.testing.expectEqual(Applied.fill, apply("bg-[#70e3c0]", &themed.default, &options).?);
    try std.testing.expectEqual(ui.Color.rgb(0x70e3c0), options.paint.fill);
    try std.testing.expectEqual(Applied.text_color, apply("text-[#e9f2fb]", &themed.default, &options).?);
    try std.testing.expectEqual(ui.Color.rgb(0xe9f2fb), options.text_color);
    try std.testing.expectEqual(Applied.radius, apply("rounded-[24px]", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 24), options.paint.radius);
    try std.testing.expectEqual(Applied.border_width, apply("border-2", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 2), options.paint.border_width);
    try std.testing.expectEqual(Applied.border_color, apply("border-[#395169]", &themed.default, &options).?);
    try std.testing.expectEqual(ui.Color.rgb(0x395169), options.paint.border_color);
    try std.testing.expectEqual(Applied.shadow, apply("shadow-[0_9px_18px_rgba(0,0,0,0.65)]", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 9), options.paint.shadow.?.offset_y);
    try std.testing.expectEqual(@as(f32, 18), options.paint.shadow.?.blur);
    try std.testing.expectEqual(@as(f32, 0.65), options.paint.shadow.?.color.a);
    try std.testing.expectEqual(Applied.opacity, apply("opacity-40", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 0.4), options.opacity);
    try std.testing.expectEqual(Applied.opacity, apply("opacity-[65%]", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 0.65), options.opacity);
    try std.testing.expectEqual(Applied.fill, apply("bg-transparent", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 0), options.paint.fill.a);
}

test "palette values and theme overrides are resolved by name" {
    const custom: Theme = .{
        .color_overrides = &.{.{ .name = "brand-500", .value = 0x123456 }},
        .spacing_overrides = &.{.{ .name = "card", .value = 22 }},
    };
    var options: ui.Options = .{};
    try std.testing.expectEqual(Applied.fill, apply("bg-zinc-900", &themed.default, &options).?);
    try std.testing.expectEqual(ui.Color.rgb(0x18181b), options.paint.fill);
    try std.testing.expectEqual(Applied.text_color, apply("text-brand-500", &custom, &options).?);
    try std.testing.expectEqual(ui.Color.rgb(0x123456), options.text_color);
    try std.testing.expectEqual(Applied.layout, apply("p-card", &custom, &options).?);
    try std.testing.expectEqual(@as(f32, 22), options.layout.padding.top);
    try std.testing.expectEqual(Applied.layout, apply("text-lg", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 18), options.font_size);
}

test "transparent works for fill, text, and border colors" {
    const tokens = [_][]const u8{ "bg-transparent", "text-transparent", "border-transparent" };
    inline for (tokens) |token| {
        var options: ui.Options = .{};
        const applied = apply(token, &themed.default, &options) orelse return error.TestUnexpectedResult;
        const resolved = switch (applied) {
            .fill => options.paint.fill,
            .text_color => options.text_color,
            .border_color => options.paint.border_color,
            else => return error.TestUnexpectedResult,
        };
        try std.testing.expectEqual(@as(f32, 0), resolved.a);
        try std.testing.expectEqual(ui.Color.rgb(0x000000).r, resolved.r);
        try std.testing.expectEqual(ui.Color.rgb(0x000000).g, resolved.g);
        try std.testing.expectEqual(ui.Color.rgb(0x000000).b, resolved.b);
    }
}

test "text size, weight, and alignment are layout-category utilities" {
    var options: ui.Options = .{};
    try std.testing.expectEqual(Applied.layout, apply("text-[25px]", &themed.default, &options).?);
    try std.testing.expectEqual(@as(f32, 25), options.font_size);
    try std.testing.expectEqual(Applied.layout, apply("font-bold", &themed.default, &options).?);
    try std.testing.expectEqual(.bold, options.font_weight);
    try std.testing.expectEqual(Applied.layout, apply("text-center", &themed.default, &options).?);
    try std.testing.expectEqual(.center, options.text_align);
    try std.testing.expectEqual(Applied.layout, apply("flex", &themed.default, &options).?);
}

test "counter example utility tokens resolve through shared rules" {
    const tokens = "min-h-screen flex flex-col items-center justify-center p-4 " ++
        "w-full max-w-[460px] gap-4 text-[13px] text-[#70e3c0] " ++
        "p-6 bg-[#172638] rounded-[24px] border border-[#395169] " ++
        "shadow-[0_9px_18px_rgba(0,0,0,0.65)] text-[25px] text-[#e9f2fb] " ++
        "text-[14px] text-[#a2b7cc] h-[100px] text-[58px] text-center " ++
        "bg-[#101d2e] rounded-[15px] flex-row gap-3 w-0 grow h-11 " ++
        "rounded-[10px] bg-[#253a50] border text-[14px] text-[#e9f2fb] " ++
        "bg-[#70e3c0] text-[#102b28] w-[78px] text-[11px] text-center";
    var iterator = std.mem.tokenizeAny(u8, tokens, " \t\r\n");
    while (iterator.next()) |token| {
        var options: ui.Options = .{};
        try std.testing.expect(apply(token, &themed.default, &options) != null);
    }
}

test "invalid and unsupported utilities do not mutate options" {
    const invalid = [_][]const u8{
        "unknown-class", "p-[nanpx]",      "w-0/0",   "opacity-101", "shadow-[1px_2px_bad_rgba(0,0,0,1)]",
        "text-[14rem]",  "border-[NaNpx]", "order-1", "gap-x-4",
    };
    for (invalid) |token| {
        var options: ui.Options = .{};
        const before = options;
        try std.testing.expectEqual(@as(?Applied, null), apply(token, &themed.default, &options));
        try std.testing.expectEqualDeep(before, options);
    }
}

test "utility application has runtime and comptime parity" {
    const static = comptime blk: {
        var options: ui.Options = .{};
        _ = apply("shadow-[0_9px_18px_rgba(0,0,0,0.65)]", &themed.default, &options) orelse @compileError("expected shadow utility");
        break :blk options;
    };
    var dynamic: ui.Options = .{};
    _ = apply("shadow-[0_9px_18px_rgba(0,0,0,0.65)]", &themed.default, &dynamic) orelse unreachable;
    try std.testing.expectEqualDeep(static, dynamic);

    const static_opacity = comptime blk: {
        var options: ui.Options = .{};
        _ = apply("opacity-[65%]", &themed.default, &options) orelse @compileError("expected opacity utility");
        break :blk options.opacity;
    };
    try std.testing.expectEqual(@as(f32, 0.65), static_opacity);
    var dynamic_opacity: ui.Options = .{};
    _ = apply("opacity-[65%]", &themed.default, &dynamic_opacity) orelse unreachable;
    try std.testing.expectEqual(static_opacity, dynamic_opacity.opacity);
}
