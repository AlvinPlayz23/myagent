const std = @import("std");
const c = @cImport({
    @cInclude("png.h");
    @cInclude("librsvg/rsvg.h");
    @cInclude("cairo.h");
});
const render = @import("../render/renderer.zig");

const max_dimension: u32 = 8192;
const max_pixels: usize = 16 * 1024 * 1024;

pub const Image = struct {
    allocator: std.mem.Allocator,
    pixels: []u8,
    width: u32,
    height: u32,

    pub fn fromPng(allocator: std.mem.Allocator, bytes: []const u8) !Image {
        if (bytes.len == 0) return error.InvalidImageData;

        var png = std.mem.zeroes(c.png_image);
        png.version = c.PNG_IMAGE_VERSION;
        if (c.png_image_begin_read_from_memory(&png, bytes.ptr, bytes.len) == 0) {
            c.png_image_free(&png);
            return error.InvalidImageData;
        }
        defer c.png_image_free(&png);

        const pixel_bytes = try rgbaByteCount(png.width, png.height);
        png.format = c.PNG_FORMAT_RGBA;
        const pixels = try allocator.alloc(u8, pixel_bytes);
        errdefer allocator.free(pixels);
        if (c.png_image_finish_read(&png, null, pixels.ptr, 0, null) == 0) return error.InvalidImageData;

        return .{ .allocator = allocator, .pixels = pixels, .width = png.width, .height = png.height };
    }

    pub fn fromSvg(allocator: std.mem.Allocator, bytes: []const u8, width: u32, height: u32) !Image {
        if (bytes.len == 0) return error.InvalidImageData;
        const pixel_bytes = try rgbaByteCount(width, height);

        var parse_error: ?*c.GError = null;
        const handle = c.rsvg_handle_new_from_data(bytes.ptr, bytes.len, &parse_error) orelse {
            if (parse_error) |err| c.g_error_free(err);
            return error.InvalidImageData;
        };
        defer c.g_object_unref(handle);
        defer if (parse_error) |err| c.g_error_free(err);

        const surface = c.cairo_image_surface_create(c.CAIRO_FORMAT_ARGB32, @intCast(width), @intCast(height));
        if (c.cairo_surface_status(surface) != c.CAIRO_STATUS_SUCCESS) {
            c.cairo_surface_destroy(surface);
            return error.SvgRasterizationFailed;
        }
        defer c.cairo_surface_destroy(surface);

        const context = c.cairo_create(surface);
        if (c.cairo_status(context) != c.CAIRO_STATUS_SUCCESS) {
            c.cairo_destroy(context);
            return error.SvgRasterizationFailed;
        }
        defer c.cairo_destroy(context);

        c.cairo_set_operator(context, c.CAIRO_OPERATOR_SOURCE);
        c.cairo_set_source_rgba(context, 0, 0, 0, 0);
        c.cairo_paint(context);
        c.cairo_set_operator(context, c.CAIRO_OPERATOR_OVER);

        var viewport = c.RsvgRectangle{
            .x = 0,
            .y = 0,
            .width = @floatFromInt(width),
            .height = @floatFromInt(height),
        };
        var render_error: ?*c.GError = null;
        const rendered = c.rsvg_handle_render_document(handle, context, &viewport, &render_error) != 0;
        defer if (render_error) |err| c.g_error_free(err);
        if (!rendered or c.cairo_status(context) != c.CAIRO_STATUS_SUCCESS) return error.SvgRasterizationFailed;

        c.cairo_surface_flush(surface);
        const stride: usize = @intCast(c.cairo_image_surface_get_stride(surface));
        const source: [*]const u32 = @ptrCast(@alignCast(c.cairo_image_surface_get_data(surface)));
        const pixels = try allocator.alloc(u8, pixel_bytes);
        errdefer allocator.free(pixels);

        for (0..height) |y| {
            for (0..width) |x| {
                const argb = source[y * (stride / @sizeOf(u32)) + x];
                const alpha: u8 = @truncate(argb >> 24);
                const offset = (y * @as(usize, width) + x) * 4;
                pixels[offset] = unpremultiply(@truncate(argb >> 16), alpha);
                pixels[offset + 1] = unpremultiply(@truncate(argb >> 8), alpha);
                pixels[offset + 2] = unpremultiply(@truncate(argb), alpha);
                pixels[offset + 3] = alpha;
            }
        }

        return .{ .allocator = allocator, .pixels = pixels, .width = width, .height = height };
    }

    pub fn deinit(self: *Image) void {
        self.allocator.free(self.pixels);
        self.* = undefined;
    }

    pub fn draw(self: *const Image, renderer: *render.Renderer, bounds: render.Rect, clip: ?render.Rect) !void {
        try renderer.drawRGBA(bounds, self.width, self.height, self.pixels, clip);
    }
};

fn rgbaByteCount(width: u32, height: u32) !usize {
    if (width == 0 or height == 0 or width > max_dimension or height > max_dimension) return error.InvalidDimensions;
    const pixels = std.math.mul(usize, width, height) catch return error.ImageTooLarge;
    if (pixels > max_pixels) return error.ImageTooLarge;
    return std.math.mul(usize, pixels, 4) catch error.ImageTooLarge;
}

fn unpremultiply(channel: u8, alpha: u8) u8 {
    if (alpha == 0) return 0;
    return @intCast(@min((@as(u16, channel) * 255 + alpha / 2) / alpha, 255));
}

test "PNG decoding returns top-first RGBA pixels and preserves alpha" {
    const png_bytes = [_]u8{
        0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
        0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x02,
        0x08, 0x06, 0x00, 0x00, 0x00, 0x72, 0xb6, 0x0d, 0x24, 0x00, 0x00, 0x00,
        0x14, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
        0x42, 0x0d, 0x20, 0x0a, 0xc8, 0x60, 0x60, 0x00, 0x00, 0x3a, 0xdc, 0x05,
        0x7c, 0x60, 0x89, 0x71, 0xa1, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
        0x44, 0xae, 0x42, 0x60, 0x82,
    };
    var image = try Image.fromPng(std.testing.allocator, &png_bytes);
    defer image.deinit();

    try std.testing.expectEqual(@as(u32, 2), image.width);
    try std.testing.expectEqual(@as(u32, 2), image.height);
    try std.testing.expectEqualSlices(u8, &.{ 255, 0, 0, 255, 0, 0, 255, 128 }, image.pixels[0..8]);
    try std.testing.expectEqualSlices(u8, &.{ 0, 255, 0, 255, 0, 0, 0, 0 }, image.pixels[8..16]);
}

test "SVG rasterization returns straight-alpha top-first RGBA pixels" {
    const svg =
        \\<svg xmlns="http://www.w3.org/2000/svg" width="2" height="2" viewBox="0 0 2 2">
        \\  <path d="M0 0h1v1H0z" fill="#ff0000"/>
        \\  <path d="M1 0h1v1h-1z" fill="#0000ff" fill-opacity=".5"/>
        \\  <path d="M0 1h1v1H0z" fill="#00ff00"/>
        \\</svg>
    ;
    var image = try Image.fromSvg(std.testing.allocator, svg, 2, 2);
    defer image.deinit();

    try std.testing.expectEqual(@as(u32, 2), image.width);
    try std.testing.expectEqualSlices(u8, &.{ 255, 0, 0, 255 }, image.pixels[0..4]);
    try std.testing.expectEqualSlices(u8, &.{ 0, 0, 255, 128 }, image.pixels[4..8]);
    try std.testing.expectEqualSlices(u8, &.{ 0, 255, 0, 255 }, image.pixels[8..12]);
    try std.testing.expectEqualSlices(u8, &.{ 0, 0, 0, 0 }, image.pixels[12..16]);
}

test "image dimensions are bounded before raster allocation" {
    try std.testing.expectError(error.InvalidDimensions, rgbaByteCount(0, 1));
    try std.testing.expectError(error.ImageTooLarge, rgbaByteCount(max_dimension, max_dimension));
}
