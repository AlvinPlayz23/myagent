const std = @import("std");
const platform = @import("platform/window.zig");
const render = @import("render/renderer.zig");
const text = @import("text/text.zig");
const ui = @import("view.zig");

pub const Options = struct {
    window: platform.Options = .{},
    clear: render.Color = render.Color.rgb(0x111a24),
    font_path: [:0]const u8 = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
    focus_color: render.Color = render.Color.rgb(0x87dbfb),
};

/// Rebuilds the view on application state changes or resize; input state is kept by semantic ID.
pub fn run(
    comptime State: type,
    allocator: std.mem.Allocator,
    options: Options,
    state: *State,
    comptime build: fn (*State, *ui.View) anyerror!void,
    comptime action: fn (*State, ui.SemanticId) void,
) !void {
    var window = try platform.Window.init(options.window);
    defer window.deinit();
    var renderer = try render.Renderer.init(allocator);
    defer renderer.deinit();
    var font = try text.Font.init(allocator, options.font_path);
    defer font.deinit();
    var view = ui.View.init(allocator);
    defer view.deinit();

    try rebuild(&view, &font, window.extent, state, build);
    try redraw(&view, &font, &renderer, &window, options);
    while (true) {
        const event: ?ui.Event = switch (window.nextEvent()) {
            .close => return,
            .resize => blk: {
                try rebuild(&view, &font, window.extent, state, build);
                break :blk null;
            },
            .redraw => null,
            .pointer_move => |p| .{ .pointer_move = .{ .x = p.x, .y = p.y } },
            .pointer_down => |p| .{ .pointer_down = .{ .x = p.x, .y = p.y } },
            .pointer_up => |p| .{ .pointer_up = .{ .x = p.x, .y = p.y } },
            .pointer_leave => .pointer_leave,
            .focus_lost => .focus_lost,
            .tab => |reverse| .{ .tab = if (reverse) .backward else .forward },
            .activate => .activate,
        };
        if (event) |input| {
            const focused = view.focused;
            const hovered = view.hovered;
            const pressed = view.pressed;
            if (view.handle(input)) |id| {
                action(state, id);
                try rebuild(&view, &font, window.extent, state, build);
            } else if (view.focused == focused and view.hovered == hovered and view.pressed == pressed) continue;
        }
        try redraw(&view, &font, &renderer, &window, options);
    }
}

fn rebuild(view: *ui.View, font: *text.Font, extent: platform.WindowExtent, state: anytype, build: anytype) !void {
    view.begin();
    try build(state, view);
    if (view.getNodes().len > 0) {
        for (view.getNodes(), 0..) |node, index| {
            if (index != 0 and node.parent == null) return error.MultipleViewRoots;
            if (node.text.len == 0) continue;
            const measured = try font.measure(node.text, node.font_size, null);
            view.setIntrinsicSize(index, .{ .w = measured.w, .h = measured.h });
        }
        try view.computeLayout(0, .{ .w = @floatFromInt(extent.width), .h = @floatFromInt(extent.height) });
    }
    view.finish();
}

fn redraw(view: *const ui.View, font: *text.Font, renderer: *render.Renderer, window: *platform.Window, options: Options) !void {
    renderer.begin(window.extent.width, window.extent.height, options.clear);
    for (view.getNodes(), 0..) |node, index| {
        const box: render.Rect = .{ .x = node.box.x, .y = node.box.y, .w = node.box.w, .h = node.box.h };
        if (box.w <= 0 or box.h <= 0) continue;
        var paint = node.paint;
        var color = node.text_color;
        if (node.kind == .button) {
            if (node.disabled) {
                paint.fill.a *= 0.45;
                paint.border_color.a *= 0.45;
                color.a *= 0.5;
            } else if (view.isPressed(index) and view.isHovered(index)) {
                paint.fill = tint(paint.fill, 0, 0.20);
            } else if (view.isHovered(index)) {
                paint.fill = tint(paint.fill, 1, 0.13);
            }
            if (view.isFocused(index)) {
                paint.border_width = @max(paint.border_width, 2);
                paint.border_color = options.focus_color;
            }
        }
        if (paint.fill.a > 0 or paint.border_width > 0 or paint.shadow != null)
            try renderer.rect(box, paint, null);
        if (node.text.len > 0) {
            const padding = node.layout.padding;
            var bounds: render.Rect = .{
                .x = box.x + padding.left,
                .y = box.y + padding.top,
                .w = box.w - padding.left - padding.right,
                .h = box.h - padding.top - padding.bottom,
            };
            if (bounds.w <= 0 or bounds.h <= 0) continue;
            const alignment: ui.TextAlign = if (node.kind == .button and node.text_align == .left) .center else node.text_align;
            if (alignment != .left or node.kind == .button) {
                const measured = try font.measure(node.text, node.font_size, bounds.w);
                // Keep wrapped lines left-aligned until per-line alignment is available.
                if (node.intrinsic_size.w <= bounds.w) {
                    const free = @max(0, bounds.w - measured.w);
                    const inset = if (alignment == .right) free else free * 0.5;
                    bounds.x += inset;
                    bounds.w -= inset;
                }
                if (node.kind == .button or alignment == .center)
                    bounds.y += @max(0, (bounds.h - measured.h) * 0.5);
            }
            try font.draw(renderer, node.text, bounds, node.font_size, color, box);
        }
    }
    renderer.flush();
    window.present();
}

fn tint(color: render.Color, target: f32, amount: f32) render.Color {
    return .{
        .r = color.r + (target - color.r) * amount,
        .g = color.g + (target - color.g) * amount,
        .b = color.b + (target - color.b) * amount,
        .a = color.a,
    };
}
