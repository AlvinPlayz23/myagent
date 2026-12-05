const std = @import("std");
const gpu = @import("../gpu/backend.zig");

pub const atlas_size = gpu.atlas_size;

pub const Rect = struct {
    x: f32,
    y: f32,
    w: f32,
    h: f32,
};

pub const Point = struct {
    x: f32,
    y: f32,
};

pub const Color = struct {
    r: f32,
    g: f32,
    b: f32,
    a: f32 = 1,

    pub const transparent: Color = .{ .r = 0, .g = 0, .b = 0, .a = 0 };

    pub fn rgb(hex: u24) Color {
        return .{
            .r = @as(f32, @floatFromInt((hex >> 16) & 0xff)) / 255.0,
            .g = @as(f32, @floatFromInt((hex >> 8) & 0xff)) / 255.0,
            .b = @as(f32, @floatFromInt(hex & 0xff)) / 255.0,
        };
    }

    pub fn rgba(hex: u24, alpha: f32) Color {
        var color = rgb(hex);
        color.a = alpha;
        return color;
    }
};

pub const Shadow = struct {
    color: Color,
    blur: f32,
    offset_x: f32 = 0,
    offset_y: f32 = 0,
};

pub const Paint = struct {
    fill: Color,
    radius: f32 = 0,
    border_width: f32 = 0,
    border_color: Color = Color.transparent,
    shadow: ?Shadow = null,
};

const Vertex = gpu.Vertex;
const initial_vertex_capacity = 60_000;

pub const Renderer = struct {
    allocator: std.mem.Allocator,
    backend: gpu.Backend,
    vertices: std.ArrayList(Vertex) = .empty,
    width: u32 = 0,
    height: u32 = 0,

    pub fn init(allocator: std.mem.Allocator) !Renderer {
        var backend = try gpu.Backend.init(allocator);
        errdefer backend.deinit();
        var vertices: std.ArrayList(Vertex) = .empty;
        errdefer vertices.deinit(allocator);
        try vertices.ensureTotalCapacity(allocator, initial_vertex_capacity);
        return .{
            .allocator = allocator,
            .backend = backend,
            .vertices = vertices,
        };
    }

    pub fn deinit(self: *Renderer) void {
        self.backend.deinit();
        self.vertices.deinit(self.allocator);
        self.* = undefined;
    }

    pub fn begin(self: *Renderer, width: u32, height: u32, clear: Color) void {
        self.vertices.clearRetainingCapacity();
        self.width = width;
        self.height = height;
        self.backend.begin(width, height, colorArray(clear));
    }

    pub fn rect(self: *Renderer, bounds: Rect, paint: Paint, clip: ?Rect) !void {
        if (!positive(bounds)) return;
        if (paint.shadow) |shadow| {
            if (shadow.color.a > 0) {
                const softness = @max(shadow.blur, 0);
                const extent = @max(softness * 3, 1);
                const origin_x = bounds.x + shadow.offset_x;
                const origin_y = bounds.y + shadow.offset_y;
                const shadow_bounds = Rect{
                    .x = origin_x - extent,
                    .y = origin_y - extent,
                    .w = bounds.w + extent * 2,
                    .h = bounds.h + extent * 2,
                };
                try self.addQuad(
                    shadow_bounds,
                    origin_x,
                    origin_y,
                    .{ .w = bounds.w, .h = bounds.h },
                    .{ .x = 0, .y = 0, .w = 0, .h = 0 },
                    shadow.color,
                    clip,
                    .{ paint.radius, 0, extent, 0 },
                    Color.transparent,
                    shadow.color,
                    4,
                );
            }
        }

        try self.addQuad(
            bounds,
            bounds.x,
            bounds.y,
            .{ .w = bounds.w, .h = bounds.h },
            .{ .x = 0, .y = 0, .w = 0, .h = 0 },
            paint.fill,
            clip,
            .{ paint.radius, @max(paint.border_width, 0), 0, 0 },
            paint.border_color,
            Color.transparent,
            0,
        );
    }

    pub fn glyph(self: *Renderer, bounds: Rect, uv: Rect, color: Color, clip: ?Rect) !void {
        if (!positive(bounds)) return;
        try self.addQuad(
            bounds,
            bounds.x,
            bounds.y,
            .{ .w = bounds.w, .h = bounds.h },
            uv,
            color,
            clip,
            .{ 0, 0, 0, 0 },
            Color.transparent,
            Color.transparent,
            1,
        );
    }

    pub fn image(self: *Renderer, bounds: Rect, uv: Rect, tint: Color, clip: ?Rect) !void {
        if (!positive(bounds)) return;
        try self.addQuad(
            bounds,
            bounds.x,
            bounds.y,
            .{ .w = bounds.w, .h = bounds.h },
            uv,
            tint,
            clip,
            .{ 0, 0, 0, 0 },
            Color.transparent,
            Color.transparent,
            2,
        );
    }

    pub fn texturedQuad(self: *Renderer, bounds: Rect, uv: Rect, tint: Color, clip: ?Rect) !void {
        try self.image(bounds, uv, tint, clip);
    }

    pub fn triangle(self: *Renderer, a: Point, b: Point, c: Point, color: Color, clip: ?Rect) !void {
        try self.vertices.ensureUnusedCapacity(self.allocator, 3);
        const clip_rect = self.effectiveClip(clip);
        const zero = Point{ .x = 0, .y = 0 };
        self.pushVertex(a, zero, zero, color, clip_rect, .{ 0, 0 }, .{ 0, 0, 0, 0 }, Color.transparent, Color.transparent, 3);
        self.pushVertex(b, zero, zero, color, clip_rect, .{ 0, 0 }, .{ 0, 0, 0, 0 }, Color.transparent, Color.transparent, 3);
        self.pushVertex(c, zero, zero, color, clip_rect, .{ 0, 0 }, .{ 0, 0, 0, 0 }, Color.transparent, Color.transparent, 3);
    }

    pub fn uploadGlyph(self: *Renderer, x: u32, y: u32, width: u32, height: u32, pixels: []const u8) void {
        self.backend.uploadGlyph(x, y, width, height, pixels);
    }

    pub fn uploadRGBA(self: *Renderer, width: u32, height: u32, pixels: []const u8) !void {
        try self.backend.uploadRGBA(width, height, pixels);
    }

    pub fn flush(self: *Renderer) void {
        self.backend.flush(self.vertices.items);
        self.vertices.clearRetainingCapacity();
    }

    fn addQuad(
        self: *Renderer,
        bounds: Rect,
        shape_x: f32,
        shape_y: f32,
        shape_size: struct { w: f32, h: f32 },
        uv: Rect,
        color: Color,
        clip: ?Rect,
        params: [4]f32,
        border_color: Color,
        shadow_color: Color,
        mode: f32,
    ) !void {
        if (!positive(bounds)) return;
        try self.vertices.ensureUnusedCapacity(self.allocator, 6);
        const clip_rect = self.effectiveClip(clip);
        const x0 = bounds.x;
        const y0 = bounds.y;
        const x1 = bounds.x + bounds.w;
        const y1 = bounds.y + bounds.h;
        const uv_left = uv.x;
        const uv_top = uv.y;
        const uv_right = uv.x + uv.w;
        const uv_bottom = uv.y + uv.h;
        const top_left = Point{ .x = x0, .y = y0 };
        const top_right = Point{ .x = x1, .y = y0 };
        const bottom_right = Point{ .x = x1, .y = y1 };
        const bottom_left = Point{ .x = x0, .y = y1 };
        const size = [2]f32{ shape_size.w, shape_size.h };
        self.pushVertex(top_left, .{ .x = uv_left, .y = uv_top }, localPoint(top_left, shape_x, shape_y), color, clip_rect, size, params, border_color, shadow_color, mode);
        self.pushVertex(top_right, .{ .x = uv_right, .y = uv_top }, localPoint(top_right, shape_x, shape_y), color, clip_rect, size, params, border_color, shadow_color, mode);
        self.pushVertex(bottom_right, .{ .x = uv_right, .y = uv_bottom }, localPoint(bottom_right, shape_x, shape_y), color, clip_rect, size, params, border_color, shadow_color, mode);
        self.pushVertex(top_left, .{ .x = uv_left, .y = uv_top }, localPoint(top_left, shape_x, shape_y), color, clip_rect, size, params, border_color, shadow_color, mode);
        self.pushVertex(bottom_right, .{ .x = uv_right, .y = uv_bottom }, localPoint(bottom_right, shape_x, shape_y), color, clip_rect, size, params, border_color, shadow_color, mode);
        self.pushVertex(bottom_left, .{ .x = uv_left, .y = uv_bottom }, localPoint(bottom_left, shape_x, shape_y), color, clip_rect, size, params, border_color, shadow_color, mode);
    }

    fn pushVertex(
        self: *Renderer,
        position: Point,
        uv: Point,
        local: Point,
        color: Color,
        clip: Rect,
        size: [2]f32,
        params: [4]f32,
        border_color: Color,
        shadow_color: Color,
        mode: f32,
    ) void {
        self.vertices.appendAssumeCapacity(.{
            .position = .{ position.x, position.y },
            .uv = .{ uv.x, uv.y },
            .local = .{ local.x, local.y },
            .color = colorArray(color),
            .clip = .{ clip.x, clip.y, clip.w, clip.h },
            .size = size,
            .params = params,
            .border_color = colorArray(border_color),
            .shadow_color = colorArray(shadow_color),
            .mode = mode,
        });
    }

    fn effectiveClip(self: *const Renderer, clip: ?Rect) Rect {
        return clip orelse .{ .x = 0, .y = 0, .w = @floatFromInt(self.width), .h = @floatFromInt(self.height) };
    }
};

fn positive(rectangle: Rect) bool {
    return rectangle.w > 0 and rectangle.h > 0;
}

fn localPoint(point: Point, origin_x: f32, origin_y: f32) Point {
    return .{ .x = point.x - origin_x, .y = point.y - origin_y };
}

fn colorArray(color: Color) [4]f32 {
    return .{ color.r, color.g, color.b, color.a };
}

test "rgb colors decode opaque 24-bit hex values" {
    const color = Color.rgb(0x12abef);
    try std.testing.expectApproxEqAbs(@as(f32, 0x12) / 255.0, color.r, 0.00001);
    try std.testing.expectApproxEqAbs(@as(f32, 0xab) / 255.0, color.g, 0.00001);
    try std.testing.expectApproxEqAbs(@as(f32, 0xef) / 255.0, color.b, 0.00001);
    try std.testing.expectEqual(@as(f32, 1), color.a);
}

test "rgba preserves an explicit alpha" {
    const color = Color.rgba(0x336699, 0.25);
    try std.testing.expectEqual(@as(f32, 0.25), color.a);
}
