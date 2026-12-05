const std = @import("std");

pub const atlas_size: u32 = 1024;
pub const color_atlas_size: u32 = 1024;

pub const Instance = extern struct {
    bounds: [4]f32,
    uv: [4]f32,
    shape_origin: [2]f32,
    size: [2]f32,
    color: [4]f32,
    clip: [4]f32,
    params: [4]f32,
    border_color: [4]f32,
    shadow_color: [4]f32,
    triangle_a: [2]f32,
    triangle_b: [2]f32,
    triangle_c: [2]f32,
    mode: f32,
};

test "instances pack one record per shape" {
    try std.testing.expectEqual(@as(usize, 39 * @sizeOf(f32)), @sizeOf(Instance));
}
