pub const Window = struct { start: usize, end: usize };

/// Returns a half-open row range for fixed-height rows, including optional overscan.
/// Runtime is constant regardless of count; offsets and sizes are measured in pixels.
pub fn visible(count: usize, row_height: f32, viewport_height: f32, scroll_offset: f32, overscan: usize) Window {
    if (count == 0 or !(row_height > 0)) return .{ .start = 0, .end = 0 };

    const row_count: f32 = @floatFromInt(count);
    const offset = if (scroll_offset > 0) scroll_offset else 0;
    const viewport = if (viewport_height > 0) viewport_height else 0;
    const first_row = @min(offset / row_height, row_count);
    const last_row = @min((offset + viewport) / row_height, row_count);
    const first = floatIndex(first_row, count, false);
    const last = floatIndex(last_row, count, true);
    const start = first - @min(first, overscan);
    const end = last + @min(count - last, overscan);
    return .{ .start = start, .end = end };
}

fn floatIndex(value: f32, count: usize, round_up: bool) usize {
    if (!(value > 0)) return 0;
    const count_as_float: f32 = @floatFromInt(count);
    if (value >= count_as_float) return count;
    const rounded = if (round_up) @ceil(value) else @floor(value);
    return @min(@as(usize, @intFromFloat(rounded)), count);
}

test "window selects visible rows with overscan" {
    const window = visible(100_000, 10, 25, 100, 2);
    try @import("std").testing.expectEqual(@as(usize, 8), window.start);
    try @import("std").testing.expectEqual(@as(usize, 15), window.end);
}

test "window clamps at list edges and handles invalid row height" {
    const top = visible(5, 10, 20, -12, 1);
    try @import("std").testing.expectEqual(@as(usize, 0), top.start);
    try @import("std").testing.expectEqual(@as(usize, 3), top.end);
    const bottom = visible(5, 10, 20, 10_000, 1);
    try @import("std").testing.expectEqual(@as(usize, 4), bottom.start);
    try @import("std").testing.expectEqual(@as(usize, 5), bottom.end);
    const invalid = visible(5, 0, 20, 0, 1);
    try @import("std").testing.expectEqual(@as(usize, 0), invalid.end);
}
