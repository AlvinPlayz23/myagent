const std = @import("std");
const platform = @import("platform/window.zig");
const render = @import("render/renderer.zig");
const text = @import("text/text.zig");
const ui = @import("view.zig");
const accessibility = @import("platform/accessibility.zig");
const visual = @import("style/visual.zig");

pub const Options = struct {
    window: platform.Options = .{},
    clear: render.Color = render.Color.rgb(0x111a24),
    font_path: [:0]const u8 = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
    focus_color: render.Color = render.Color.rgb(0x87dbfb),
    accessibility_preview: bool = false,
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
    return runWithUpdates(State, allocator, options, state, build, action, null);
}

pub fn runWithUpdates(
    comptime State: type,
    allocator: std.mem.Allocator,
    options: Options,
    state: *State,
    comptime build: fn (*State, *ui.View) anyerror!void,
    comptime action: fn (*State, ui.SemanticId) void,
    comptime update: ?fn (*State) anyerror!bool,
) !void {
    var window = try platform.Window.init(options.window);
    defer window.deinit();
    var renderer = try render.Renderer.init(allocator);
    defer renderer.deinit();
    var font = try text.Font.init(allocator, options.font_path);
    defer font.deinit();
    var view = ui.View.init(allocator);
    defer view.deinit();

    const accessible = if (options.accessibility_preview) accessibility.Bridge.init(allocator, options.window.title) catch |err| blk: {
        std.log.warn("AT-SPI not available: {s}", .{@errorName(err)});
        break :blk null;
    } else null;
    defer if (accessible) |bridge| bridge.deinit();

    try rebuild(&view, &font, window.extent, state, build);
    syncAccessibility(accessible, &view, &window, allocator);
    try redraw(&view, &font, &renderer, &window, options);
    const interval_ms = 120;
    var clock = if (update != null) try std.time.Timer.start() else {};
    while (true) {
        if (accessible) |bridge| {
            bridge.pump();
            for (0..64) |_| {
                var request = bridge.takeRequest() orelse break;
                defer request.deinit(allocator);
                switch (request) {
                    .activate => |item| if (accessibleAction(&view, item)) |id| {
                        action(state, id);
                        try rebuild(&view, &font, window.extent, state, build);
                        syncAccessibility(bridge, &view, &window, allocator);
                        try redraw(&view, &font, &renderer, &window, options);
                    },
                    .focus => |item| if (accessibleButton(&view, item)) |node| {
                        view.focused = node.semantic_id;
                        window.requestFocus();
                        syncAccessibility(bridge, &view, &window, allocator);
                        try redraw(&view, &font, &renderer, &window, options);
                    },
                    else => {},
                }
            }
        }
        const input_event = if (update) |poll| blk: {
            const elapsed_ms = clock.read() / std.time.ns_per_ms;
            if (elapsed_ms >= interval_ms) {
                clock.reset();
                if (try poll(state)) {
                    _ = view.handle(.focus_lost);
                    try rebuild(&view, &font, window.extent, state, build);
                    syncAccessibility(accessible, &view, &window, allocator);
                    try redraw(&view, &font, &renderer, &window, options);
                }
            }
            const remaining = @max(1, interval_ms -| (clock.read() / std.time.ns_per_ms));
            const timeout = if (accessible == null) remaining else @min(30, remaining);
            break :blk (try window.nextEventTimeout(@intCast(timeout))) orelse continue;
        } else if (accessible != null)
            (try window.nextEventTimeout(30)) orelse continue
        else
            window.nextEvent();
        const event: ?ui.Event = switch (input_event) {
            .close => return,
            .resize => blk: {
                try rebuild(&view, &font, window.extent, state, build);
                syncAccessibility(accessible, &view, &window, allocator);
                break :blk null;
            },
            .redraw => null,
            .moved, .focus_gained => {
                syncAccessibility(accessible, &view, &window, allocator);
                continue;
            },
            .pointer_move => |p| .{ .pointer_move = .{ .x = p.x, .y = p.y } },
            .pointer_down => |p| .{ .pointer_down = .{ .x = p.x, .y = p.y } },
            .pointer_up => |p| .{ .pointer_up = .{ .x = p.x, .y = p.y } },
            .pointer_leave => .pointer_leave,
            .focus_lost => .focus_lost,
            .tab => |reverse| .{ .tab = if (reverse) .backward else .forward },
            .activate, .activate_space => .activate,
            else => continue,
        };
        if (event) |input| {
            const focused = view.focused;
            const hover_target = view.hover_target;
            const pressed = view.pressed;
            if (view.handle(input)) |id| {
                action(state, id);
                try rebuild(&view, &font, window.extent, state, build);
                syncAccessibility(accessible, &view, &window, allocator);
            } else {
                if (view.focused != focused or input == .focus_lost) syncAccessibility(accessible, &view, &window, allocator);
                if (view.focused == focused and view.hover_target == hover_target and view.pressed == pressed) continue;
            }
        }
        try redraw(&view, &font, &renderer, &window, options);
    }
}

fn accessibleAction(view: *const ui.View, id: []const u8) ?ui.SemanticId {
    const node = accessibleButton(view, id) orelse return null;
    return node.action_id;
}

fn accessibleButton(view: *const ui.View, id: []const u8) ?ui.Node {
    if (!std.mem.startsWith(u8, id, "id_")) return null;
    const semantic = std.fmt.parseInt(ui.SemanticId, id[3..], 16) catch return null;
    for (view.getNodes()) |node| {
        if (node.semantic_id == semantic and node.kind == .button and !node.disabled)
            return node;
    }
    return null;
}

fn syncAccessibility(bridge: ?*accessibility.Bridge, view: *const ui.View, window: *const platform.Window, allocator: std.mem.Allocator) void {
    const target = bridge orelse return;
    const origin = window.screenOrigin();
    target.setWindowBounds(.{ .x = origin.x, .y = origin.y, .width = window.extent.width, .height = window.extent.height });
    publishAccessibility(target, view, window.extent, window.focused, allocator) catch |err|
        std.log.warn("cannot update AT-SPI tree: {s}", .{@errorName(err)});
}

fn publishAccessibility(bridge: *accessibility.Bridge, view: *const ui.View, extent: platform.WindowExtent, window_focused: bool, allocator: std.mem.Allocator) !void {
    var arena = std.heap.ArenaAllocator.init(allocator);
    defer arena.deinit();
    const a = arena.allocator();
    var items: std.ArrayList(accessibility.Item) = .empty;
    const width: f32 = @floatFromInt(extent.width);
    const height: f32 = @floatFromInt(extent.height);
    for (view.getNodes(), 0..) |node, index| {
        if (node.kind == .div or (node.text.len == 0 and node.kind != .button)) continue;
        const x = std.math.clamp(node.box.x, 0, width);
        const y = std.math.clamp(node.box.y, 0, height);
        const right = std.math.clamp(node.box.x + node.box.w, x, width);
        const bottom = std.math.clamp(node.box.y + node.box.h, y, height);
        if (right <= x or bottom <= y) continue;
        try items.append(a, .{
            .id = if (node.semantic_id) |id| try std.fmt.allocPrint(a, "id_{x}", .{id}) else try std.fmt.allocPrint(a, "node_{d}", .{index}),
            .name = if (node.text.len == 0) "Button" else node.text,
            .role = if (node.kind == .button) .button else .label,
            .action = node.kind == .button and node.semantic_id != null and node.action_id != null,
            .text = if (node.kind == .label) .{ .bytes = node.text } else null,
            .bounds = .{ .x = @intFromFloat(x), .y = @intFromFloat(y), .width = @intFromFloat(right - x), .height = @intFromFloat(bottom - y) },
            .state = .{
                .enabled = !node.disabled,
                .sensitive = !node.disabled,
                .focusable = node.kind == .button and !node.disabled,
                .focused = window_focused and view.isFocused(index),
            },
        });
    }
    try bridge.setItems(items.items);
}

fn rebuild(view: *ui.View, font: *text.Font, extent: platform.WindowExtent, state: anytype, build: anytype) !void {
    view.begin();
    try build(state, view);
    if (view.getNodes().len > 0) {
        for (view.getNodes(), 0..) |node, index| {
            if (index != 0 and node.parent == null) return error.MultipleViewRoots;
            if (node.text.len == 0) continue;
            const measured = try font.measureStyled(node.text, node.font_size, null, node.font_weight);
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
        const appearance = appearanceFor(node, .{
            .hovered = view.isHovered(index),
            .focused = view.isFocused(index),
            .pressed = view.isPressed(index),
        }, options.focus_color);
        const paint = appearance.paint;
        if (paint.fill.a > 0 or (paint.border_width > 0 and paint.border_color.a > 0) or paint.shadow != null)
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
                const measured = try font.measureStyled(node.text, node.font_size, bounds.w, node.font_weight);
                // Keep wrapped lines left-aligned until per-line alignment is available.
                if (node.intrinsic_size.w <= bounds.w) {
                    const free = @max(0, bounds.w - measured.w);
                    const inset = if (alignment == .right) free else free * 0.5;
                    bounds.x += inset;
                }
                if (node.kind == .button or alignment == .center)
                    bounds.y += @max(0, (bounds.h - measured.h) * 0.5);
            }
            try font.drawStyled(renderer, node.text, bounds, node.font_size, appearance.text_color, box, node.font_weight);
        }
    }
    renderer.flush();
    window.present();
}

const Interaction = struct {
    hovered: bool = false,
    focused: bool = false,
    pressed: bool = false,
};

fn appearanceFor(node: ui.Node, input: Interaction, focus_color: render.Color) visual.Appearance {
    var result: visual.Appearance = .{ .paint = node.paint, .text_color = node.text_color, .opacity = node.opacity };
    if (node.disabled) {
        const patch = node.variants.disabled;
        if (node.kind == .button and patch.opacity == null) {
            if (patch.fill == null) result.paint.fill.a *= 0.45;
            if (patch.border_color == null) result.paint.border_color.a *= 0.45;
            if (patch.text_color == null) result.text_color.a *= 0.5;
        }
        result.apply(patch);
    } else {
        if (input.hovered) {
            if (node.kind == .button and node.variants.hover.fill == null)
                result.paint.fill = tint(result.paint.fill, 1, 0.13);
            result.apply(node.variants.hover);
        }
        if (input.focused) {
            if (node.kind == .button) {
                if (node.variants.focus.border_width == null)
                    result.paint.border_width = @max(result.paint.border_width, 2);
                if (node.variants.focus.border_color == null)
                    result.paint.border_color = focus_color;
            }
            result.apply(node.variants.focus);
        }
        if (input.pressed and input.hovered and node.kind == .button)
            result.paint.fill = tint(result.paint.fill, 0, 0.20);
    }
    result.fade();
    return result;
}

fn tint(color: render.Color, target: f32, amount: f32) render.Color {
    return .{
        .r = color.r + (target - color.r) * amount,
        .g = color.g + (target - color.g) * amount,
        .b = color.b + (target - color.b) * amount,
        .a = color.a,
    };
}

test "button variants merge visual changes without replacing unrelated fields" {
    var view = ui.View.init(std.testing.allocator);
    defer view.deinit();
    const base = render.Color.rgb(0x112233);
    const text_color = render.Color.rgb(0xffeedd);
    const hover = render.Color.rgb(0x335577);
    const border = render.Color.rgb(0x446688);
    const blue = render.Color.rgb(0x2266aa);
    _ = try view.add(null, .{
        .kind = .button,
        .text_color = text_color,
        .paint = .{ .fill = base },
        .variants = .{
            .hover = .{ .fill = hover },
            .focus = .{ .border_width = 3, .border_color = border },
            .disabled = .{ .fill = blue, .opacity = 0.4 },
        },
    });
    var node = view.getNodes()[0];
    const interaction: Interaction = .{ .hovered = true, .focused = true };
    const enabled = appearanceFor(node, interaction, base);
    try std.testing.expectEqual(hover, enabled.paint.fill);
    try std.testing.expectEqual(border, enabled.paint.border_color);
    try std.testing.expectEqual(@as(f32, 3), enabled.paint.border_width);
    try std.testing.expectEqual(text_color, enabled.text_color);

    node.disabled = true;
    const disabled = appearanceFor(node, interaction, base);
    try std.testing.expectEqual(render.Color.rgba(0x2266aa, 0.4), disabled.paint.fill);
    try std.testing.expectEqual(@as(f32, 0), disabled.paint.border_width);
    try std.testing.expectEqual(@as(f32, 0.4), disabled.text_color.a);
}

test "accessibility resolves a stable button id to the latest action" {
    var view = ui.View.init(std.testing.allocator);
    defer view.deinit();
    _ = try view.add(null, .{ .kind = .button, .semantic_id = 0xaa, .action_id = 4, .disabled = true });
    try std.testing.expectEqual(@as(?ui.SemanticId, null), accessibleAction(&view, "id_aa"));
    view.begin();
    _ = try view.add(null, .{ .kind = .button, .semantic_id = 0xaa, .action_id = 9 });
    try std.testing.expectEqual(@as(?ui.SemanticId, 9), accessibleAction(&view, "id_aa"));
    try std.testing.expectEqual(@as(?ui.SemanticId, null), accessibleAction(&view, "node_0"));
}
