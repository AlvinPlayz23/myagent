const std = @import("std");
const layout = @import("layout.zig");

const Fixture = struct {
    name: []const u8,
    run: *const fn (std.mem.Allocator) anyerror!void,
};

/// Small runner for named cases from zafi's inline flexbox regression tests.
pub const selected_upstream = [_]Fixture{
    .{ .name = "flex wrap creates independent cross-axis lines", .run = wrapLines },
    .{ .name = "flex distributed justification expands inter-item gaps", .run = spaceBetween },
    .{ .name = "flexing freezes max violations and redistributes remaining space", .run = maxClampRedistribution },
    .{ .name = "flex reverse direction and auto margins use main-axis free space", .run = reverseDirection },
    .{ .name = "flex child layout receives used size for percentage descendants", .run = percentageDescendant },
};

pub fn runUpstream(allocator: std.mem.Allocator) !void {
    for (selected_upstream) |fixture| fixture.run(allocator) catch |err| {
        std.log.err("upstream layout fixture failed: {s}", .{fixture.name});
        return err;
    };
}

fn check(comptime expected: f32, actual: f32) !void {
    try std.testing.expectApproxEqAbs(expected, actual, 0.001);
}

fn wrapLines(allocator: std.mem.Allocator) !void {
    const children = [_]usize{ 1, 2 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .width = .{ .px = 50 }, .height = .{ .px = 40 }, .wrap = .wrap }, .children = &children },
        .{ .style = .{ .width = .{ .px = 30 }, .height = .{ .px = 10 } } },
        .{ .style = .{ .width = .{ .px = 30 }, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(allocator, &nodes, 0, .{ .w = 50, .h = 40 }, &result);
    try check(0, result[1].y);
    try check(20, result[2].y);
}

fn spaceBetween(allocator: std.mem.Allocator) !void {
    const children = [_]usize{ 1, 2, 3 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .width = .{ .px = 100 }, .height = .{ .px = 20 }, .justify_content = .space_between }, .children = &children },
        .{ .style = .{ .width = .{ .px = 10 }, .height = .{ .px = 10 } } },
        .{ .style = .{ .width = .{ .px = 10 }, .height = .{ .px = 10 } } },
        .{ .style = .{ .width = .{ .px = 10 }, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(allocator, &nodes, 0, .{ .w = 100, .h = 20 }, &result);
    try check(0, result[1].x);
    try check(45, result[2].x);
    try check(90, result[3].x);
}

fn maxClampRedistribution(allocator: std.mem.Allocator) !void {
    const children = [_]usize{ 1, 2 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .width = .{ .px = 100 }, .height = .{ .px = 20 } }, .children = &children },
        .{ .style = .{ .flex_basis = .{ .px = 20 }, .flex_grow = 1, .height = .{ .px = 10 } } },
        .{ .style = .{ .flex_basis = .{ .px = 20 }, .flex_grow = 1, .max_width = .{ .px = 30 }, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(allocator, &nodes, 0, .{ .w = 100, .h = 20 }, &result);
    try check(70, result[1].w);
    try check(30, result[2].w);
}

fn reverseDirection(allocator: std.mem.Allocator) !void {
    const children = [_]usize{ 1, 2 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .direction = .row_reverse, .width = .{ .px = 100 }, .height = .{ .px = 20 } }, .children = &children },
        .{ .style = .{ .width = .{ .px = 20 }, .height = .{ .px = 10 } } },
        .{ .style = .{ .width = .{ .px = 30 }, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(allocator, &nodes, 0, .{ .w = 100, .h = 20 }, &result);
    try check(80, result[1].x);
    try check(50, result[2].x);
}

fn percentageDescendant(allocator: std.mem.Allocator) !void {
    const root_children = [_]usize{1};
    const child_children = [_]usize{2};
    const nodes = [_]layout.Node{
        .{ .children = &root_children },
        .{ .style = .{ .width = .{ .percent = 0.5 }, .height = .{ .px = 20 } }, .children = &child_children },
        .{ .style = .{ .width = .{ .percent = 1 }, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(allocator, &nodes, 0, .{ .w = 80, .h = 30 }, &result);
    try check(40, result[1].w);
    try check(40, result[2].w);
}

test "selected zafi flex fixtures" {
    try runUpstream(std.testing.allocator);
}

test "intrinsic leaves use padding and row gap" {
    const children = [_]usize{ 1, 2 };
    const nodes = [_]layout.Node{
        .{
            .style = .{ .padding = .{ .top = 2, .right = 6, .bottom = 2, .left = 4 }, .gap = 5 },
            .children = &children,
        },
        .{ .intrinsic = .{ .w = 12, .h = 8 } },
        .{ .intrinsic = .{ .w = 18, .h = 8 } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(std.testing.allocator, &nodes, 0, .{ .w = 100, .h = 40 }, &result);
    try check(4, result[1].x);
    try check(12, result[1].w);
    try check(21, result[2].x);
    try check(18, result[2].w);
}

test "flex shrink divides negative free space by base size" {
    const children = [_]usize{ 1, 2 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .width = .{ .px = 90 }, .height = .{ .px = 20 } }, .children = &children },
        .{ .style = .{ .flex_basis = .{ .px = 60 }, .height = .{ .px = 10 } } },
        .{ .style = .{ .flex_basis = .{ .px = 60 }, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(std.testing.allocator, &nodes, 0, .{ .w = 90, .h = 20 }, &result);
    try check(45, result[1].w);
    try check(45, result[2].w);
}

test "flex growth distributes free space after the gap" {
    const children = [_]usize{ 1, 2 };
    const nodes = [_]layout.Node{
        .{ .style = .{ .width = .{ .px = 100 }, .height = .{ .px = 20 }, .gap = 10 }, .children = &children },
        .{ .style = .{ .flex_basis = .{ .px = 20 }, .flex_grow = 1, .height = .{ .px = 10 } } },
        .{ .style = .{ .flex_basis = .{ .px = 20 }, .flex_grow = 1, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(std.testing.allocator, &nodes, 0, .{ .w = 100, .h = 20 }, &result);
    try check(45, result[1].w);
    try check(55, result[2].x);
}

test "column direction supports center alignment" {
    const children = [_]usize{ 1, 2 };
    const nodes = [_]layout.Node{
        .{
            .style = .{
                .direction = .column,
                .width = .{ .px = 50 },
                .height = .{ .px = 60 },
                .gap = 5,
                .align_items = .center,
                .justify_content = .center,
            },
            .children = &children,
        },
        .{ .style = .{ .width = .{ .px = 10 }, .height = .{ .px = 10 } } },
        .{ .style = .{ .width = .{ .px = 20 }, .height = .{ .px = 10 } } },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try layout.compute(std.testing.allocator, &nodes, 0, .{ .w = 50, .h = 60 }, &result);
    try check(20, result[1].x);
    try check(17.5, result[1].y);
    try check(15, result[2].x);
    try check(32.5, result[2].y);
}

test "invalid child graphs and short output are rejected" {
    const children = [_]usize{1};
    const cycle = [_]usize{0};
    const nodes = [_]layout.Node{
        .{ .children = &children },
        .{ .children = &cycle },
    };
    var result: [nodes.len]layout.Rect = undefined;
    try std.testing.expectError(error.InvalidTree, layout.compute(std.testing.allocator, &nodes, 0, .{ .w = 10, .h = 10 }, &result));
    try std.testing.expectError(error.OutputTooSmall, layout.compute(std.testing.allocator, nodes[0..1], 0, .{ .w = 10, .h = 10 }, result[0..0]));
}
