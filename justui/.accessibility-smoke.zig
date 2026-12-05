const std = @import("std");
const access = @import("src/platform/accessibility.zig");
pub fn main() !void {
    var bridge = try access.Bridge.init(std.heap.page_allocator, "Accessibility smoke");
    defer bridge.deinit();
    bridge.setWindowBounds(.{ .x = 20, .y = 30, .width = 640, .height = 480 });
    const nodes = [_]access.Item{
        .{ .id = "title", .role = .heading, .name = "Accessible title", .bounds = .{ .x = 10, .y = 12, .width = 200, .height = 32 } },
        .{ .id = "ok", .role = .button, .name = "Confirm", .parent = "title", .bounds = .{ .x = 3, .y = 5, .width = 80, .height = 24 }, .state = .{ .focusable = true, .enabled = true } },
    };
    try bridge.setItems(&nodes);
    std.debug.print("READY {s}\n", .{bridge.unique_name});
    std.Thread.sleep(60 * std.time.ns_per_s);
}
