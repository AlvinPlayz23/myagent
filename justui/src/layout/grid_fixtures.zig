const std = @import("std");
const layout = @import("layout.zig");

fn rect(x: f32, y: f32, w: f32, h: f32) layout.Rect {
    return .{ .x = x, .y = y, .w = w, .h = h };
}

fn expectRect(expected: layout.Rect, actual: layout.Rect) !void {
    try std.testing.expectApproxEqAbs(expected.x, actual.x, 0.001);
    try std.testing.expectApproxEqAbs(expected.y, actual.y, 0.001);
    try std.testing.expectApproxEqAbs(expected.w, actual.w, 0.001);
    try std.testing.expectApproxEqAbs(expected.h, actual.h, 0.001);
}

fn runFixture(nodes: []const layout.Node, viewport: layout.Size, expected: []const layout.Rect) !void {
    try std.testing.expectEqual(nodes.len, expected.len);

    const actual = try std.testing.allocator.alloc(layout.Rect, nodes.len);
    defer std.testing.allocator.free(actual);
    try layout.compute(std.testing.allocator, nodes, 0, viewport, actual);

    for (expected, actual) |want, got| try expectRect(want, got);
}

test "Taffy grid_basic equal columns auto-place all items" {
    const children = [_]usize{ 1, 2, 3, 4, 5, 6, 7, 8, 9 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .display = .grid, .width = .{ .px = 120 }, .height = .{ .px = 120 }, .grid_columns = 3 }, .children = &children },
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
    };
    const expected = [_]layout.Rect{
        rect(0, 0, 120, 120),
        rect(0, 0, 40, 40),
        rect(40, 0, 40, 40),
        rect(80, 0, 40, 40),
        rect(0, 40, 40, 40),
        rect(40, 40, 40, 40),
        rect(80, 40, 40, 40),
        rect(0, 80, 40, 40),
        rect(40, 80, 40, 40),
        rect(80, 80, 40, 40),
    };
    try runFixture(&nodes, .{ .w = 120, .h = 120 }, &expected);
}

test "Taffy grid_gap equal columns and auto rows preserve every cell rect" {
    const children = [_]usize{ 1, 2, 3, 4, 5, 6, 7, 8, 9 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .display = .grid, .width = .{ .px = 200 }, .height = .{ .px = 200 }, .grid_columns = 3, .gap = 40 }, .children = &children },
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
    };
    const expected = [_]layout.Rect{
        rect(0, 0, 200, 200),
        rect(0, 0, 40, 40),
        rect(80, 0, 40, 40),
        rect(160, 0, 40, 40),
        rect(0, 80, 40, 40),
        rect(80, 80, 40, 40),
        rect(160, 80, 40, 40),
        rect(0, 160, 40, 40),
        rect(80, 160, 40, 40),
        rect(160, 160, 40, 40),
    };
    try runFixture(&nodes, .{ .w = 200, .h = 200 }, &expected);
}

test "Taffy grid_basic_with_padding offsets each auto-placed child" {
    const rows = [_]layout.GridTrack{ .{ .px = 40 }, .{ .px = 40 }, .{ .px = 40 } };
    const children = [_]usize{ 1, 2, 3, 4, 5, 6, 7, 8, 9 };
    const nodes = [_]layout.Node{
        .{ .style = .{
            .display = .grid,
            .width = .{ .px = 180 },
            .height = .{ .px = 160 },
            .grid_columns = 3,
            .grid_row_tracks = &rows,
            .padding = .{ .top = 10, .right = 20, .bottom = 30, .left = 40 },
        }, .children = &children },
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
        .{},
    };
    const expected = [_]layout.Rect{
        rect(0, 0, 180, 160),
        rect(40, 10, 40, 40),
        rect(80, 10, 40, 40),
        rect(120, 10, 40, 40),
        rect(40, 50, 40, 40),
        rect(80, 50, 40, 40),
        rect(120, 50, 40, 40),
        rect(40, 90, 40, 40),
        rect(80, 90, 40, 40),
        rect(120, 90, 40, 40),
    };
    try runFixture(&nodes, .{ .w = 180, .h = 160 }, &expected);
}

test "Taffy grid_align_items_sized_center centers the first cell item" {
    const rows = [_]layout.GridTrack{ .{ .px = 40 }, .{ .px = 40 }, .{ .px = 40 } };
    const children = [_]usize{1};
    const nodes = [_]layout.Node{
        .{ .style = .{
            .display = .grid,
            .width = .{ .px = 120 },
            .height = .{ .px = 120 },
            .grid_columns = 3,
            .grid_row_tracks = &rows,
            .align_items = .center,
        }, .children = &children },
        .{ .style = .{ .width = .{ .px = 20 }, .height = .{ .px = 20 } } },
    };
    const expected = [_]layout.Rect{ rect(0, 0, 120, 120), rect(0, 10, 20, 20) };
    try runFixture(&nodes, .{ .w = 120, .h = 120 }, &expected);
}

test "Taffy grid_align_self_sized_all preserves all eight item rects" {
    const columns = [_]layout.GridTrack{ .{ .px = 40 }, .{ .px = 40 }, .{ .px = 40 } };
    const rows = [_]layout.GridTrack{ .{ .px = 40 }, .{ .px = 40 }, .{ .px = 40 } };
    const children = [_]usize{ 1, 2, 3, 4, 5, 6, 7, 8 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .display = .grid, .width = .{ .px = 120 }, .height = .{ .px = 120 }, .grid_column_tracks = &columns, .grid_row_tracks = &rows }, .children = &children },
        .{ .style = .{ .width = .{ .px = 20 }, .height = .{ .px = 20 }, .align_self = .start } },
        .{ .style = .{ .width = .{ .px = 60 }, .height = .{ .px = 60 }, .align_self = .start } },
        .{ .style = .{ .width = .{ .px = 20 }, .height = .{ .px = 20 }, .align_self = .end } },
        .{ .style = .{ .width = .{ .px = 60 }, .height = .{ .px = 60 }, .align_self = .end } },
        .{ .style = .{ .width = .{ .px = 20 }, .height = .{ .px = 20 }, .align_self = .center } },
        .{ .style = .{ .width = .{ .px = 60 }, .height = .{ .px = 60 }, .align_self = .center } },
        .{ .style = .{ .width = .{ .px = 20 }, .height = .{ .px = 20 }, .align_self = .stretch } },
        .{ .style = .{ .width = .{ .px = 60 }, .height = .{ .px = 60 }, .align_self = .stretch } },
    };
    const expected = [_]layout.Rect{
        rect(0, 0, 120, 120),
        rect(0, 0, 20, 20),
        rect(40, 0, 60, 60),
        rect(80, 20, 20, 20),
        rect(0, 20, 60, 60),
        rect(40, 50, 20, 20),
        rect(80, 30, 60, 60),
        rect(0, 80, 20, 20),
        rect(40, 80, 60, 60),
    };
    try runFixture(&nodes, .{ .w = 120, .h = 120 }, &expected);
}

test "Taffy grid_fr_span_2_proportion places a spanning item across weighted tracks" {
    const columns = [_]layout.GridTrack{ .{ .fr = 1 }, .{ .fr = 2 } };
    const rows = [_]layout.GridTrack{ .{ .px = 40 }, .{ .px = 40 } };
    const children = [_]usize{ 1, 2, 3 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .display = .grid, .width = .{ .px = 60 }, .height = .{ .px = 80 }, .grid_column_tracks = &columns, .grid_row_tracks = &rows }, .children = &children },
        .{ .style = .{ .width = .{ .px = 60 }, .grid_column_span = 2 } },
        .{},
        .{},
    };
    const expected = [_]layout.Rect{
        rect(0, 0, 60, 80),
        rect(0, 0, 60, 40),
        rect(0, 40, 20, 40),
        rect(20, 40, 40, 40),
    };
    try runFixture(&nodes, .{ .w = 60, .h = 80 }, &expected);
}

test "Taffy grid_percent_item_inside_stretch_item lays out nested percentage widths" {
    const root_children = [_]usize{1};
    const nested_children = [_]usize{2};
    const nodes = [_]layout.Node{
        .{ .style = .{ .display = .grid, .width = .{ .px = 100 }, .height = .{ .px = 100 }, .grid_columns = 1 }, .children = &root_children },
        .{ .style = .{ .display = .grid, .grid_columns = 1 }, .children = &nested_children },
        .{ .style = .{ .display = .grid, .grid_columns = 1, .width = .{ .percent = 0.5 } } },
    };
    const expected = [_]layout.Rect{
        rect(0, 0, 100, 100),
        rect(0, 0, 100, 100),
        rect(0, 0, 50, 100),
    };
    try runFixture(&nodes, .{ .w = 100, .h = 100 }, &expected);
}

test "Taffy grid_auto_rows adaptation sizes implicit rows from intrinsic children" {
    const children = [_]usize{ 1, 2, 3, 4 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .display = .grid, .width = .{ .px = 120 }, .height = .{ .px = 100 }, .grid_columns = 2, .align_items = .start, .justify_items = .start }, .children = &children },
        .{ .intrinsic = .{ .w = 10, .h = 20 } },
        .{ .intrinsic = .{ .w = 30, .h = 30 } },
        .{ .intrinsic = .{ .w = 15, .h = 10 } },
        .{ .intrinsic = .{ .w = 20, .h = 25 } },
    };
    const expected = [_]layout.Rect{
        rect(0, 0, 120, 100),
        rect(0, 0, 10, 20),
        rect(60, 0, 30, 30),
        rect(0, 52.5, 15, 10),
        rect(60, 52.5, 20, 25),
    };
    try runFixture(&nodes, .{ .w = 120, .h = 100 }, &expected);
}
