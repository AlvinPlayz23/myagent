const std = @import("std");

pub const Size = struct {
    w: f32 = 0,
    h: f32 = 0,
};

pub const Rect = struct {
    x: f32 = 0,
    y: f32 = 0,
    w: f32 = 0,
    h: f32 = 0,
};

pub const Dimension = union(enum) {
    auto,
    px: f32,
    percent: f32,
};

pub const Edges = struct {
    top: f32 = 0,
    right: f32 = 0,
    bottom: f32 = 0,
    left: f32 = 0,
};

pub const Direction = enum { row, row_reverse, column, column_reverse };
pub const Wrap = enum { nowrap, wrap };
pub const Align = enum { start, center, end, stretch };
pub const AlignContent = enum { start, center, end, space_between, space_around, space_evenly, stretch };
pub const Justify = enum { start, center, end, space_between, space_around, space_evenly };

/// Dimensions are outer (padding-inclusive) sizes; percentages are fractions.
pub const Style = struct {
    direction: Direction = .row,
    wrap: Wrap = .nowrap,
    width: Dimension = .auto,
    height: Dimension = .auto,
    min_width: Dimension = .auto,
    max_width: Dimension = .auto,
    min_height: Dimension = .auto,
    max_height: Dimension = .auto,
    flex_grow: f32 = 0,
    flex_shrink: f32 = 1,
    flex_basis: Dimension = .auto,
    gap: f32 = 0,
    padding: Edges = .{},
    align_items: Align = .stretch,
    align_self: ?Align = null,
    align_content: AlignContent = .stretch,
    justify_content: Justify = .start,
};

/// Children are indices into the same flat node slice.
pub const Node = struct {
    style: Style = .{},
    children: []const usize = &.{},
    intrinsic: Size = .{},
};

pub const LayoutError = error{
    InvalidRoot,
    InvalidTree,
    InvalidDimension,
    OutputTooSmall,
};

/// Computes absolute rectangles for the root and all its descendants.
/// An auto-sized root takes the viewport size. Unreachable output entries are zeroed.
pub fn compute(
    allocator: std.mem.Allocator,
    nodes: []const Node,
    root: usize,
    viewport: Size,
    out: []Rect,
) !void {
    if (root >= nodes.len) return error.InvalidRoot;
    if (out.len < nodes.len) return error.OutputTooSmall;
    if (!validSize(viewport)) return error.InvalidDimension;

    const seen = try allocator.alloc(bool, nodes.len);
    defer allocator.free(seen);
    @memset(seen, false);
    try validateTree(nodes, root, seen);
    @memset(out[0..nodes.len], .{});

    const root_style = nodes[root].style;
    const root_w = rootDimension(root_style.width, viewport.w);
    const root_h = rootDimension(root_style.height, viewport.h);
    const root_rect = Rect{
        .w = clampAxis(root_w, root_style.min_width, root_style.max_width, viewport.w),
        .h = clampAxis(root_h, root_style.min_height, root_style.max_height, viewport.h),
    };
    try layoutNode(allocator, nodes, root, root_rect, out);
}

fn validSize(size: Size) bool {
    return std.math.isFinite(size.w) and std.math.isFinite(size.h) and size.w >= 0 and size.h >= 0;
}

fn validateDimension(dimension: Dimension) LayoutError!void {
    switch (dimension) {
        .auto => {},
        .px, .percent => |value| {
            if (!std.math.isFinite(value) or value < 0) return error.InvalidDimension;
        },
    }
}

fn validateStyle(style: Style) LayoutError!void {
    try validateDimension(style.width);
    try validateDimension(style.height);
    try validateDimension(style.min_width);
    try validateDimension(style.max_width);
    try validateDimension(style.min_height);
    try validateDimension(style.max_height);
    try validateDimension(style.flex_basis);
    if (!std.math.isFinite(style.flex_grow) or style.flex_grow < 0 or
        !std.math.isFinite(style.flex_shrink) or style.flex_shrink < 0 or
        !std.math.isFinite(style.gap) or style.gap < 0 or
        !validEdges(style.padding)) return error.InvalidDimension;
}

fn validEdges(edges: Edges) bool {
    return std.math.isFinite(edges.top) and edges.top >= 0 and
        std.math.isFinite(edges.right) and edges.right >= 0 and
        std.math.isFinite(edges.bottom) and edges.bottom >= 0 and
        std.math.isFinite(edges.left) and edges.left >= 0;
}

fn validateTree(nodes: []const Node, index: usize, seen: []bool) LayoutError!void {
    if (index >= nodes.len or seen[index]) return error.InvalidTree;
    seen[index] = true;
    try validateStyle(nodes[index].style);
    if (!validSize(nodes[index].intrinsic)) return error.InvalidDimension;
    for (nodes[index].children) |child| try validateTree(nodes, child, seen);
}

fn rootDimension(dimension: Dimension, viewport: f32) f32 {
    return switch (dimension) {
        .auto => viewport,
        .px => |value| value,
        .percent => |fraction| viewport * fraction,
    };
}

fn resolve(dimension: Dimension, available: f32) ?f32 {
    return switch (dimension) {
        .auto => null,
        .px => |value| value,
        .percent => |fraction| available * fraction,
    };
}

fn clampAxis(value: f32, minimum: Dimension, maximum: Dimension, available: f32) f32 {
    var result = value;
    if (resolve(minimum, available)) |min| result = @max(result, min);
    if (resolve(maximum, available)) |max| result = @min(result, max);
    return @max(0, result);
}

fn paddingSize(edges: Edges) Size {
    return .{ .w = edges.left + edges.right, .h = edges.top + edges.bottom };
}

fn isRow(direction: Direction) bool {
    return direction == .row or direction == .row_reverse;
}

fn isReverse(direction: Direction) bool {
    return direction == .row_reverse or direction == .column_reverse;
}

fn measuredSize(nodes: []const Node, index: usize, available: Size) LayoutError!Size {
    const node = nodes[index];
    const style = node.style;
    const padding = paddingSize(style.padding);
    const specified_w = resolve(style.width, available.w);
    const specified_h = resolve(style.height, available.h);
    const child_available = Size{
        .w = @max(0, (specified_w orelse available.w) - padding.w),
        .h = @max(0, (specified_h orelse available.h) - padding.h),
    };

    var content = node.intrinsic;
    if (node.children.len > 0) {
        const row = isRow(style.direction);
        var total_main: f32 = 0;
        var max_cross: f32 = 0;
        for (node.children, 0..) |child, child_index| {
            const child_size = try measuredSize(nodes, child, child_available);
            const main = if (resolve(nodes[child].style.flex_basis, if (row) child_available.w else child_available.h)) |basis|
                basis
            else if (row)
                child_size.w
            else
                child_size.h;
            total_main += main;
            max_cross = @max(max_cross, if (row) child_size.h else child_size.w);
            if (child_index > 0) total_main += style.gap;
        }
        content = if (row)
            .{ .w = total_main, .h = max_cross }
        else
            .{ .w = max_cross, .h = total_main };
    }

    const result = Size{
        .w = clampAxis(specified_w orelse content.w + padding.w, style.min_width, style.max_width, available.w),
        .h = clampAxis(specified_h orelse content.h + padding.h, style.min_height, style.max_height, available.h),
    };
    return result;
}

fn layoutNode(
    allocator: std.mem.Allocator,
    nodes: []const Node,
    index: usize,
    rect: Rect,
    out: []Rect,
) anyerror!void {
    const node = nodes[index];
    const style = node.style;
    out[index] = rect;
    const child_count = node.children.len;
    if (child_count == 0) return;

    const pad = style.padding;
    const row = isRow(style.direction);
    const reverse = isReverse(style.direction);
    const inner = Size{
        .w = @max(0, rect.w - pad.left - pad.right),
        .h = @max(0, rect.h - pad.top - pad.bottom),
    };
    const main_available = if (row) inner.w else inner.h;
    const cross_available = if (row) inner.h else inner.w;

    const bases = try allocator.alloc(f32, child_count);
    defer allocator.free(bases);
    const crosses = try allocator.alloc(f32, child_count);
    defer allocator.free(crosses);
    const targets = try allocator.alloc(f32, child_count);
    defer allocator.free(targets);
    const line_starts = try allocator.alloc(usize, child_count);
    defer allocator.free(line_starts);
    const line_ends = try allocator.alloc(usize, child_count);
    defer allocator.free(line_ends);
    const line_crosses = try allocator.alloc(f32, child_count);
    defer allocator.free(line_crosses);
    const line_positions = try allocator.alloc(f32, child_count);
    defer allocator.free(line_positions);

    var line_count: usize = 1;
    line_starts[0] = 0;
    var line_main: f32 = 0;
    for (node.children, 0..) |child, child_index| {
        const natural = try measuredSize(nodes, child, inner);
        const child_style = nodes[child].style;
        const main_dimension = if (row) child_style.width else child_style.height;
        const min_main = if (row) child_style.min_width else child_style.min_height;
        const max_main = if (row) child_style.max_width else child_style.max_height;
        const min_cross = if (row) child_style.min_height else child_style.min_width;
        const max_cross = if (row) child_style.max_height else child_style.max_width;
        const main_axis = if (row) inner.w else inner.h;
        const cross_axis = if (row) inner.h else inner.w;
        const natural_main = if (row) natural.w else natural.h;
        const basis = resolve(child_style.flex_basis, main_axis) orelse
            (resolve(main_dimension, main_axis) orelse natural_main);
        bases[child_index] = clampAxis(basis, min_main, max_main, main_axis);
        crosses[child_index] = clampAxis(if (row) natural.h else natural.w, min_cross, max_cross, cross_axis);
        targets[child_index] = bases[child_index];

        const line_start = line_starts[line_count - 1];
        const added = bases[child_index] + (if (child_index > line_start) style.gap else 0);
        if (style.wrap == .wrap and child_index > line_start and line_main + added > main_available) {
            line_ends[line_count - 1] = child_index;
            line_starts[line_count] = child_index;
            line_count += 1;
            line_main = bases[child_index];
        } else {
            line_main += added;
        }
    }
    line_ends[line_count - 1] = child_count;

    for (0..line_count) |line| {
        var line_cross: f32 = 0;
        for (line_starts[line]..line_ends[line]) |child_index| {
            line_cross = @max(line_cross, crosses[child_index]);
        }
        line_crosses[line] = line_cross;
    }

    const total_cross_gap = style.gap * @as(f32, @floatFromInt(line_count - 1));
    var used_cross = total_cross_gap;
    for (line_crosses[0..line_count]) |line_cross| used_cross += line_cross;
    const free_cross = @max(0, cross_available - used_cross);
    var cross_leading: f32 = 0;
    var cross_extra_gap: f32 = 0;
    switch (style.align_content) {
        .stretch => {
            const addition = if (line_count > 0) free_cross / @as(f32, @floatFromInt(line_count)) else 0;
            for (line_crosses[0..line_count]) |*line_cross| line_cross.* += addition;
        },
        .center => cross_leading = free_cross / 2,
        .end => cross_leading = free_cross,
        .space_between => {
            if (line_count > 1) cross_extra_gap = free_cross / @as(f32, @floatFromInt(line_count - 1));
        },
        .space_around => {
            cross_extra_gap = free_cross / @as(f32, @floatFromInt(line_count));
            cross_leading = cross_extra_gap / 2;
        },
        .space_evenly => {
            cross_extra_gap = free_cross / @as(f32, @floatFromInt(line_count + 1));
            cross_leading = cross_extra_gap;
        },
        .start => {},
    }

    var cross_cursor = cross_leading;
    for (0..line_count) |line| {
        line_positions[line] = cross_cursor;
        cross_cursor += line_crosses[line] + style.gap + cross_extra_gap;
    }

    for (0..line_count) |line| {
        const start = line_starts[line];
        const end = line_ends[line];
        const count = end - start;
        const gap_total = style.gap * @as(f32, @floatFromInt(count -| 1));
        try distributeFlex(
            allocator,
            nodes,
            node.children[start..end],
            bases[start..end],
            targets[start..end],
            main_available - gap_total,
            main_available,
            row,
        );
        var used_main = style.gap * @as(f32, @floatFromInt(count - 1));
        for (targets[start..end]) |target| used_main += target;
        const free_main = @max(0, main_available - used_main);
        var main_leading: f32 = 0;
        var main_extra_gap: f32 = 0;
        justify(style.justify_content, free_main, count, &main_leading, &main_extra_gap);

        var cursor = main_leading;
        for (start..end) |child_index| {
            const child = node.children[child_index];
            const child_style = nodes[child].style;
            const cross_dimension = if (row) child_style.height else child_style.width;
            const min_cross = if (row) child_style.min_height else child_style.min_width;
            const max_cross = if (row) child_style.max_height else child_style.max_width;
            const alignment_value = child_style.align_self orelse style.align_items;
            const line_cross = line_crosses[line];
            var child_cross = crosses[child_index];
            if (alignment_value == .stretch and cross_dimension == .auto) child_cross = line_cross;
            child_cross = clampAxis(child_cross, min_cross, max_cross, cross_available);
            const cross_offset: f32 = switch (alignment_value) {
                .start, .stretch => 0,
                .center => @max(0, line_cross - child_cross) / 2,
                .end => @max(0, line_cross - child_cross),
            };
            const main_size = targets[child_index];
            const main_position = if (reverse) main_available - cursor - main_size else cursor;
            const cross_position = line_positions[line] + cross_offset;
            const child_rect = if (row)
                Rect{
                    .x = rect.x + pad.left + main_position,
                    .y = rect.y + pad.top + cross_position,
                    .w = main_size,
                    .h = child_cross,
                }
            else
                Rect{
                    .x = rect.x + pad.left + cross_position,
                    .y = rect.y + pad.top + main_position,
                    .w = child_cross,
                    .h = main_size,
                };
            try layoutNode(allocator, nodes, child, child_rect, out);
            cursor += main_size + style.gap + main_extra_gap;
        }
    }
}

fn distributeFlex(
    allocator: std.mem.Allocator,
    nodes: []const Node,
    children: []const usize,
    bases: []const f32,
    targets: []f32,
    available: f32,
    percent_basis: f32,
    row: bool,
) !void {
    var base_total: f32 = 0;
    for (bases) |base| base_total += base;
    var remaining = available - base_total;
    if (remaining == 0 or children.len == 0) return;

    const frozen = try allocator.alloc(bool, children.len);
    defer allocator.free(frozen);
    @memset(frozen, false);
    for (0..children.len + 1) |_| {
        var weight: f32 = 0;
        for (children, 0..) |child, i| {
            if (frozen[i]) continue;
            const child_style = nodes[child].style;
            weight += if (remaining > 0) child_style.flex_grow else bases[i] * child_style.flex_shrink;
        }
        if (weight <= 0) break;

        var clamped_any = false;
        var distributed: f32 = 0;
        const pass_remaining = remaining;
        for (children, 0..) |child, i| {
            if (frozen[i]) continue;
            const child_style = nodes[child].style;
            const factor = if (remaining > 0) child_style.flex_grow else bases[i] * child_style.flex_shrink;
            const proposed = targets[i] + pass_remaining * factor / weight;
            const min_dimension = if (row) child_style.min_width else child_style.min_height;
            const max_dimension = if (row) child_style.max_width else child_style.max_height;
            const min = resolve(min_dimension, percent_basis) orelse 0;
            const max = resolve(max_dimension, percent_basis) orelse std.math.inf(f32);
            const clamped = std.math.clamp(proposed, min, max);
            if (clamped != proposed) {
                distributed += clamped - targets[i];
                targets[i] = clamped;
                frozen[i] = true;
                clamped_any = true;
            }
        }
        if (!clamped_any) {
            for (children, 0..) |child, i| {
                if (frozen[i]) continue;
                const child_style = nodes[child].style;
                const factor = if (remaining > 0) child_style.flex_grow else bases[i] * child_style.flex_shrink;
                targets[i] += pass_remaining * factor / weight;
            }
            break;
        }
        remaining -= distributed;
    }
}

fn justify(alignment: Justify, free: f32, count: usize, leading: *f32, extra_gap: *f32) void {
    if (count == 0) return;
    const count_f: f32 = @floatFromInt(count);
    switch (alignment) {
        .start => {},
        .center => leading.* = free / 2,
        .end => leading.* = free,
        .space_between => {
            if (count > 1) extra_gap.* = free / @as(f32, @floatFromInt(count - 1));
        },
        .space_around => {
            extra_gap.* = free / count_f;
            leading.* = extra_gap.* / 2;
        },
        .space_evenly => {
            extra_gap.* = free / (count_f + 1);
            leading.* = extra_gap.*;
        },
    }
}

test {
    _ = @import("fixtures.zig");
    _ = @import("taffy_generated.zig");
}
