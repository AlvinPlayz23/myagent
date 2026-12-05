const std = @import("std");
const layout = @import("layout.zig");

fn expectRect(expected: layout.Rect, actual: layout.Rect) !void {
    try std.testing.expectApproxEqAbs(expected.x, actual.x, 0.001);
    try std.testing.expectApproxEqAbs(expected.y, actual.y, 0.001);
    try std.testing.expectApproxEqAbs(expected.w, actual.w, 0.001);
    try std.testing.expectApproxEqAbs(expected.h, actual.h, 0.001);
}

fn runSingleChild(
    allocator: std.mem.Allocator,
    parent_style: layout.Style,
    child_style: layout.Style,
    viewport: layout.Size,
    expected_child: layout.Rect,
) !void {
    const children = [_]usize{1};
    const nodes = [_]layout.Node{
        .{ .style = parent_style, .children = &children },
        .{ .style = child_style },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(allocator, &nodes, 0, viewport, &result);
    try expectRect(expected_child, result[1]);
}

fn compareGeneratedCases(allocator: std.mem.Allocator) !void {
    try runSingleChild(
        allocator,
        .{ .width = .{ .px = 100 }, .height = .{ .px = 100 }, .align_items = .center },
        .{ .width = .{ .px = 10 }, .height = .{ .px = 10 } },
        .{ .w = 100, .h = 100 },
        .{ .x = 0, .y = 45, .w = 10, .h = 10 },
    );

    try runSingleChild(
        allocator,
        .{ .width = .{ .px = 100 }, .height = .{ .px = 100 }, .align_items = .start },
        .{ .width = .{ .px = 10 }, .height = .{ .px = 10 } },
        .{ .w = 100, .h = 100 },
        .{ .x = 0, .y = 0, .w = 10, .h = 10 },
    );

    try runSingleChild(
        allocator,
        .{ .width = .{ .px = 100 }, .height = .{ .px = 100 }, .align_items = .end },
        .{ .width = .{ .px = 10 }, .height = .{ .px = 10 } },
        .{ .w = 100, .h = 100 },
        .{ .x = 0, .y = 90, .w = 10, .h = 10 },
    );

    try runSingleChild(
        allocator,
        .{ .width = .{ .px = 100 }, .height = .{ .px = 100 } },
        .{ .width = .{ .px = 10 } },
        .{ .w = 100, .h = 100 },
        .{ .x = 0, .y = 0, .w = 10, .h = 100 },
    );

    try runSingleChild(
        allocator,
        .{ .width = .{ .px = 100 }, .height = .{ .px = 100 } },
        .{ .width = .{ .px = 10 }, .height = .{ .px = 10 }, .align_self = .center },
        .{ .w = 100, .h = 100 },
        .{ .x = 0, .y = 45, .w = 10, .h = 10 },
    );

    const children = [_]usize{ 1, 2 };
    const grow_nodes = [_]layout.Node{
        .{
            .style = .{ .width = .{ .px = 100 }, .height = .{ .px = 50 } },
            .children = &children,
        },
        .{ .style = .{ .flex_basis = .{ .px = 10 }, .flex_grow = 1, .width = .{ .px = 50 }, .height = .{ .px = 50 } } },
        .{ .style = .{ .flex_basis = .{ .px = 10 }, .flex_grow = 1, .width = .{ .px = 0 }, .height = .{ .px = 50 } } },
    };
    var grow_result: [grow_nodes.len]layout.Rect = undefined;
    try layout.compute(allocator, &grow_nodes, 0, .{ .w = 100, .h = 50 }, &grow_result);
    try expectRect(.{ .x = 0, .y = 0, .w = 50, .h = 50 }, grow_result[1]);
    try expectRect(.{ .x = 50, .y = 0, .w = 50, .h = 50 }, grow_result[2]);
}

test "selected generated Taffy CSS flex fixtures" {
    try compareGeneratedCases(std.testing.allocator);
}
