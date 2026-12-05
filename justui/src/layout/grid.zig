//! Sparse row-major placement follows the auto-placement cursor in zafi's
//! `src/compute/grid/placement.zig` and Taffy's `compute/grid/placement.rs`.
//! Fraction sizing is the zero-minimum subset of Taffy v0.7.7's
//! `compute/grid/track_sizing.rs::expand_flexible_tracks` and
//! `find_size_of_fr`; intrinsic contribution batching is intentionally omitted.

const std = @import("std");

pub const Track = union(enum) {
    px: f32,
    fr: f32,
};

pub const Placement = struct {
    row: usize,
    column: usize,
    column_span: usize,
};

pub fn validTrack(track: Track) bool {
    return switch (track) {
        .px => |value| std.math.isFinite(value) and value >= 0,
        .fr => |value| std.math.isFinite(value) and value > 0,
    };
}

/// Places each item at the first unoccupied cell at or after the sparse cursor.
pub fn placeItems(
    allocator: std.mem.Allocator,
    column_count: usize,
    column_spans: []const u16,
) ![]Placement {
    if (column_count == 0) return error.InvalidGrid;
    const cells = std.math.mul(usize, column_count, column_spans.len) catch return error.InvalidGrid;
    const occupied = try allocator.alloc(bool, cells);
    defer allocator.free(occupied);
    @memset(occupied, false);

    const placements = try allocator.alloc(Placement, column_spans.len);
    errdefer allocator.free(placements);

    var cursor_row: usize = 0;
    var cursor_column: usize = 0;
    for (column_spans, 0..) |span_value, item_index| {
        const span: usize = span_value;
        if (span == 0 or span > column_count) return error.InvalidGrid;

        var row = cursor_row;
        var column = cursor_column;
        while (true) {
            if (column + span > column_count) {
                row += 1;
                column = 0;
                continue;
            }

            var collision: ?usize = null;
            for (column..column + span) |candidate| {
                if (occupied[row * column_count + candidate]) {
                    collision = candidate;
                    break;
                }
            }
            if (collision) |at| {
                column = at + 1;
                continue;
            }

            placements[item_index] = .{ .row = row, .column = column, .column_span = span };
            for (column..column + span) |cell| occupied[row * column_count + cell] = true;
            cursor_row = row;
            cursor_column = column + span;
            break;
        }
    }
    return placements;
}

/// Resolves fixed tracks, fractional tracks, and intrinsic implicit tracks.
/// Empty `tracks` uses `fallback_fr_count` equal fractional tracks first.
pub fn sizeTracks(
    allocator: std.mem.Allocator,
    tracks: []const Track,
    fallback_fr_count: usize,
    required_count: usize,
    available: f32,
    gap: f32,
    auto_sizes: []const f32,
) ![]f32 {
    const base_count = if (tracks.len == 0) fallback_fr_count else tracks.len;
    const count = @max(base_count, required_count);
    const sizes = try allocator.alloc(f32, count);
    errdefer allocator.free(sizes);

    var fixed_total: f32 = 0;
    var fr_total: f32 = 0;
    for (0..count) |index| {
        if (tracks.len == 0 and index < fallback_fr_count) {
            sizes[index] = 0;
            fr_total += 1;
        } else if (index < tracks.len) {
            switch (tracks[index]) {
                .px => |value| {
                    sizes[index] = value;
                    fixed_total += value;
                },
                .fr => |value| {
                    sizes[index] = 0;
                    fr_total += value;
                },
            }
        } else {
            sizes[index] = if (index < auto_sizes.len) auto_sizes[index] else 0;
            fixed_total += sizes[index];
        }
    }

    const gaps = if (count > 1) gap * @as(f32, @floatFromInt(count - 1)) else 0;
    const fr_size = if (fr_total > 0)
        @max(0, available - gaps - fixed_total) / fr_total
    else
        0;
    for (0..count) |index| {
        if (tracks.len == 0 and index < fallback_fr_count) {
            sizes[index] = fr_size;
        } else if (index < tracks.len) {
            switch (tracks[index]) {
                .px => {},
                .fr => |value| sizes[index] = fr_size * value,
            }
        }
    }
    return sizes;
}

test "sparse row-major placement advances past spans without backfilling" {
    const spans = [_]u16{ 2, 1, 1, 2, 1 };
    const cells = try placeItems(std.testing.allocator, 3, &spans);
    defer std.testing.allocator.free(cells);

    try std.testing.expectEqual(Placement{ .row = 0, .column = 0, .column_span = 2 }, cells[0]);
    try std.testing.expectEqual(Placement{ .row = 0, .column = 2, .column_span = 1 }, cells[1]);
    try std.testing.expectEqual(Placement{ .row = 1, .column = 0, .column_span = 1 }, cells[2]);
    try std.testing.expectEqual(Placement{ .row = 1, .column = 1, .column_span = 2 }, cells[3]);
    try std.testing.expectEqual(Placement{ .row = 2, .column = 0, .column_span = 1 }, cells[4]);
}

test "fixed and fractional tracks consume available space" {
    const tracks = [_]Track{ .{ .px = 20 }, .{ .fr = 1 }, .{ .fr = 2 } };
    const sizes = try sizeTracks(std.testing.allocator, &tracks, 0, 0, 100, 5, &.{});
    defer std.testing.allocator.free(sizes);

    try std.testing.expectApproxEqAbs(@as(f32, 20), sizes[0], 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 23.333334), sizes[1], 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 46.666668), sizes[2], 0.001);
}
