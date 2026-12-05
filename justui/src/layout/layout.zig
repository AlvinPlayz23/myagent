const std = @import("std");
const grid = @import("grid.zig");

pub const max_grid_columns: u16 = 64;
pub const Display = enum { flex, grid };
/// A fixed size or a zero-minimum fractional grid track.
/// Track lists override the equal-fraction `grid_columns` shorthand.
pub const GridTrack = grid.Track;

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
    display: Display = .flex,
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
    grid_columns: u16 = 1,
    grid_column_span: u16 = 1,
    grid_column_tracks: []const GridTrack = &.{},
    grid_row_tracks: []const GridTrack = &.{},
    padding: Edges = .{},
    align_items: Align = .stretch,
    align_self: ?Align = null,
    justify_items: Align = .stretch,
    justify_self: ?Align = null,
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
    InvalidGrid,
    OutputTooSmall,
    OutOfMemory,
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
    if (style.grid_column_span == 0 or style.grid_column_span > max_grid_columns or
        style.grid_column_tracks.len > max_grid_columns or
        (style.display == .grid and style.grid_column_tracks.len == 0 and
            (style.grid_columns == 0 or style.grid_columns > max_grid_columns))) return error.InvalidGrid;
    for (style.grid_column_tracks) |track| {
        if (!grid.validTrack(track)) return error.InvalidGrid;
    }
    for (style.grid_row_tracks) |track| {
        if (!grid.validTrack(track)) return error.InvalidGrid;
    }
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

fn measuredSize(allocator: std.mem.Allocator, nodes: []const Node, index: usize, available: Size) LayoutError!Size {
    const node = nodes[index];
    const style = node.style;
    const padding = paddingSize(style.padding);
    const specified_w = resolve(style.width, available.w);
    const specified_h = resolve(style.height, available.h);
    const child_available = Size{
        .w = @max(0, (specified_w orelse available.w) - padding.w),
        .h = @max(0, (specified_h orelse available.h) - padding.h),
    };
    if (style.display == .grid) return measuredGridSize(allocator, nodes, index, available, child_available);

    var content = node.intrinsic;
    if (node.children.len > 0) {
        const row = isRow(style.direction);
        var total_main: f32 = 0;
        var max_cross: f32 = 0;
        for (node.children, 0..) |child, child_index| {
            const child_size = try measuredSize(allocator, nodes, child, child_available);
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

fn gridColumnCount(style: Style) usize {
    return if (style.grid_column_tracks.len > 0)
        style.grid_column_tracks.len
    else
        @intCast(style.grid_columns);
}

fn placeGridChildren(
    allocator: std.mem.Allocator,
    nodes: []const Node,
    node: Node,
) LayoutError![]grid.Placement {
    const spans = try allocator.alloc(u16, node.children.len);
    defer allocator.free(spans);
    for (node.children, 0..) |child, index| spans[index] = nodes[child].style.grid_column_span;
    return grid.placeItems(allocator, gridColumnCount(node.style), spans);
}

fn requiredGridRows(placements: []const grid.Placement) usize {
    var rows: usize = 0;
    for (placements) |placement| rows = @max(rows, placement.row + 1);
    return rows;
}

fn trackSpanSize(sizes: []const f32, start: usize, span: usize, gap: f32) f32 {
    var result: f32 = 0;
    for (start..start + span) |index| result += sizes[index];
    if (span > 1) result += gap * @as(f32, @floatFromInt(span - 1));
    return result;
}

fn trackTotal(sizes: []const f32, gap: f32) f32 {
    var result: f32 = 0;
    for (sizes) |size| result += size;
    if (sizes.len > 1) result += gap * @as(f32, @floatFromInt(sizes.len - 1));
    return result;
}

fn measuredGridSize(
    allocator: std.mem.Allocator,
    nodes: []const Node,
    index: usize,
    available: Size,
    content_available: Size,
) LayoutError!Size {
    const node = nodes[index];
    const style = node.style;
    const padding = paddingSize(style.padding);
    const placements = try placeGridChildren(allocator, nodes, node);
    defer allocator.free(placements);

    const columns = try grid.sizeTracks(
        allocator,
        style.grid_column_tracks,
        if (style.grid_column_tracks.len == 0) @intCast(style.grid_columns) else 0,
        0,
        content_available.w,
        style.gap,
        &.{},
    );
    defer allocator.free(columns);
    const spacing = columnSpacing(style, columns, content_available.w);
    const row_count = requiredGridRows(placements);
    const row_bases = try allocator.alloc(f32, row_count);
    defer allocator.free(row_bases);
    @memset(row_bases, 0);

    for (node.children, placements) |child, placement| {
        const cell_w = trackSpanSize(columns, placement.column, placement.column_span, spacing.gap);
        const natural = try measuredSize(allocator, nodes, child, .{ .w = cell_w, .h = content_available.h });
        if (placement.row >= style.grid_row_tracks.len) {
            row_bases[placement.row] = @max(row_bases[placement.row], natural.h);
        }
    }

    const rows = try grid.sizeTracks(
        allocator,
        style.grid_row_tracks,
        0,
        row_count,
        content_available.h,
        style.gap,
        row_bases,
    );
    defer allocator.free(rows);

    const column_content = trackTotal(columns, style.gap);
    const row_content = trackTotal(rows, style.gap);
    return .{
        .w = clampAxis(resolve(style.width, available.w) orelse column_content + padding.w, style.min_width, style.max_width, available.w),
        .h = clampAxis(resolve(style.height, available.h) orelse row_content + padding.h, style.min_height, style.max_height, available.h),
    };
}

const ColumnSpacing = struct { leading: f32 = 0, gap: f32 };

fn columnSpacing(style: Style, columns: []const f32, width: f32) ColumnSpacing {
    var result: ColumnSpacing = .{ .gap = style.gap };
    var extra: f32 = 0;
    justify(style.justify_content, @max(0, width - trackTotal(columns, style.gap)), columns.len, &result.leading, &extra);
    result.gap += extra;
    return result;
}

fn trackPositions(
    allocator: std.mem.Allocator,
    sizes: []const f32,
    gap: f32,
    leading: f32,
    extra_gap: f32,
) ![]f32 {
    const positions = try allocator.alloc(f32, sizes.len);
    var cursor = leading;
    for (sizes, 0..) |size, index| {
        positions[index] = cursor;
        cursor += size;
        if (index + 1 < sizes.len) cursor += gap + extra_gap;
    }
    return positions;
}

fn alignTrackContent(alignment: AlignContent, free: f32, count: usize, leading: *f32, extra_gap: *f32) void {
    if (count == 0) return;
    switch (alignment) {
        .start, .stretch => {},
        .center => leading.* = free / 2,
        .end => leading.* = free,
        .space_between => if (count > 1) {
            extra_gap.* = free / @as(f32, @floatFromInt(count - 1));
        },
        .space_around => {
            extra_gap.* = free / @as(f32, @floatFromInt(count));
            leading.* = extra_gap.* / 2;
        },
        .space_evenly => {
            extra_gap.* = free / @as(f32, @floatFromInt(count + 1));
            leading.* = extra_gap.*;
        },
    }
}

fn alignedOffset(alignment: Align, available: f32, size: f32) f32 {
    return switch (alignment) {
        .start, .stretch => 0,
        .center => (available - size) / 2,
        .end => available - size,
    };
}

fn stretchImplicitRows(rows: []f32, explicit_count: usize, free: f32) bool {
    if (rows.len <= explicit_count) return false;
    const implicit_count = rows.len - explicit_count;
    const extra = free / @as(f32, @floatFromInt(implicit_count));
    for (rows[explicit_count..]) |*size| size.* += extra;
    return true;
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
    if (style.display == .grid) {
        try layoutGridNode(allocator, nodes, index, rect, out);
        return;
    }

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
        const natural = try measuredSize(allocator, nodes, child, inner);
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

fn layoutGridNode(
    allocator: std.mem.Allocator,
    nodes: []const Node,
    index: usize,
    rect: Rect,
    out: []Rect,
) anyerror!void {
    const node = nodes[index];
    const style = node.style;
    const pad = style.padding;
    const inner = Size{
        .w = @max(0, rect.w - pad.left - pad.right),
        .h = @max(0, rect.h - pad.top - pad.bottom),
    };
    const placements = try placeGridChildren(allocator, nodes, node);
    defer allocator.free(placements);

    const columns = try grid.sizeTracks(
        allocator,
        style.grid_column_tracks,
        if (style.grid_column_tracks.len == 0) @intCast(style.grid_columns) else 0,
        0,
        inner.w,
        style.gap,
        &.{},
    );
    defer allocator.free(columns);
    const spacing = columnSpacing(style, columns, inner.w);

    const row_count = requiredGridRows(placements);
    const row_bases = try allocator.alloc(f32, row_count);
    defer allocator.free(row_bases);
    @memset(row_bases, 0);
    for (node.children, placements) |child, placement| {
        const cell_w = trackSpanSize(columns, placement.column, placement.column_span, spacing.gap);
        const natural = try measuredSize(allocator, nodes, child, .{ .w = cell_w, .h = inner.h });
        if (placement.row >= style.grid_row_tracks.len) {
            row_bases[placement.row] = @max(row_bases[placement.row], natural.h);
        }
    }

    const rows = try grid.sizeTracks(
        allocator,
        style.grid_row_tracks,
        0,
        row_count,
        inner.h,
        style.gap,
        row_bases,
    );
    defer allocator.free(rows);

    var row_free = @max(0, inner.h - trackTotal(rows, style.gap));
    if (style.align_content == .stretch) {
        const explicit_count = if (style.grid_row_tracks.len == 0) 0 else @min(style.grid_row_tracks.len, rows.len);
        if (stretchImplicitRows(rows, explicit_count, row_free)) row_free = 0;
    }
    var row_leading: f32 = 0;
    var row_extra_gap: f32 = 0;
    alignTrackContent(style.align_content, row_free, rows.len, &row_leading, &row_extra_gap);

    const column_positions = try trackPositions(allocator, columns, spacing.gap, spacing.leading, 0);
    defer allocator.free(column_positions);
    const row_positions = try trackPositions(allocator, rows, style.gap, row_leading, row_extra_gap);
    defer allocator.free(row_positions);

    for (node.children, placements) |child, placement| {
        const child_style = nodes[child].style;
        const alignment = child_style.align_self orelse style.align_items;
        const justification = child_style.justify_self orelse style.justify_items;
        const cell_w = trackSpanSize(columns, placement.column, placement.column_span, spacing.gap);
        const cell_h = rows[placement.row];
        const natural = try measuredSize(allocator, nodes, child, .{ .w = cell_w, .h = cell_h });
        const child_w = clampAxis(
            resolve(child_style.width, cell_w) orelse if (justification == .stretch) cell_w else natural.w,
            child_style.min_width,
            child_style.max_width,
            cell_w,
        );
        const child_h = clampAxis(
            resolve(child_style.height, cell_h) orelse if (alignment == .stretch) cell_h else natural.h,
            child_style.min_height,
            child_style.max_height,
            cell_h,
        );
        const child_rect = Rect{
            .x = rect.x + pad.left + column_positions[placement.column] + alignedOffset(justification, cell_w, child_w),
            .y = rect.y + pad.top + row_positions[placement.row] + alignedOffset(alignment, cell_h, child_h),
            .w = child_w,
            .h = child_h,
        };
        try layoutNode(allocator, nodes, child, child_rect, out);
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

test "grid spans place rows, stretch intrinsic tracks, align items, and lay out descendants" {
    const children = [_]usize{ 1, 2, 3, 4 };
    const nested = [_]usize{5};
    const nodes = [_]Node{
        .{ .style = .{
            .display = .grid,
            .width = .{ .px = 100 },
            .height = .{ .px = 60 },
            .grid_columns = 3,
            .gap = 4,
            .padding = .{ .top = 3, .right = 2, .bottom = 1, .left = 2 },
        }, .children = &children },
        .{ .style = .{ .display = .grid, .grid_column_span = 2 }, .children = &nested, .intrinsic = .{ .w = 11, .h = 10 } },
        .{ .style = .{
            .width = .{ .px = 10 },
            .height = .{ .px = 8 },
            .align_self = .center,
        } },
        .{ .intrinsic = .{ .w = 8, .h = 8 } },
        .{ .style = .{ .grid_column_span = 2 }, .intrinsic = .{ .w = 12, .h = 12 } },
        .{ .intrinsic = .{ .w = 5, .h = 6 } },
    };
    var out: [nodes.len]Rect = undefined;
    try compute(std.testing.allocator, &nodes, 0, .{ .w = 100, .h = 60 }, &out);

    try std.testing.expectApproxEqAbs(@as(f32, 2), out[1].x, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 3), out[1].y, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 62.666668), out[1].w, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 24), out[1].h, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 68.666664), out[2].x, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 11), out[2].y, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 31), out[3].y, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 35.333332), out[4].x, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 2), out[5].x, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 3), out[5].y, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 24), out[5].h, 0.001);
}

test "grid track lists size fixed and fractional columns and rows" {
    const children = [_]usize{ 1, 2, 3 };
    const nodes = [_]Node{
        .{ .style = .{
            .display = .grid,
            .width = .{ .px = 100 },
            .height = .{ .px = 50 },
            .grid_columns = 2,
            .grid_column_tracks = &.{ .{ .px = 20 }, .{ .fr = 1 } },
            .grid_row_tracks = &.{ .{ .px = 15 }, .{ .fr = 1 } },
        }, .children = &children },
        .{},
        .{},
        .{ .intrinsic = .{ .w = 7, .h = 10 } },
    };
    var out: [nodes.len]Rect = undefined;
    try compute(std.testing.allocator, &nodes, 0, .{ .w = 100, .h = 50 }, &out);

    try std.testing.expectApproxEqAbs(@as(f32, 20), out[1].w, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 80), out[2].w, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 15), out[1].h, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 15), out[2].h, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 15), out[3].y, 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 35), out[3].h, 0.001);
}

test "column spans use the parent template and include distributed space between tracks" {
    const nodes = [_]Node{
        .{ .style = .{
            .display = .grid,
            .grid_column_tracks = &.{ .{ .px = 20 }, .{ .px = 20 } },
            .grid_row_tracks = &.{.{ .px = 30 }},
            .justify_content = .space_between,
        }, .children = &.{1} },
        .{ .style = .{
            .display = .grid,
            .grid_column_span = 2,
            .grid_column_tracks = &.{.{ .fr = 1 }},
            .justify_items = .end,
        }, .children = &.{2} },
        .{ .style = .{ .width = .{ .px = 10 } } },
    };
    var out: [nodes.len]Rect = undefined;
    try compute(std.testing.allocator, &nodes, 0, .{ .w = 100, .h = 30 }, &out);
    try std.testing.expectEqual(Rect{ .w = 100, .h = 30 }, out[1]);
    try std.testing.expectEqual(Rect{ .x = 90, .w = 10, .h = 30 }, out[2]);

    var invalid = nodes;
    invalid[1].style.grid_column_span = 3;
    try std.testing.expectError(error.InvalidGrid, compute(std.testing.allocator, &invalid, 0, .{ .w = 100, .h = 30 }, &out));
}
