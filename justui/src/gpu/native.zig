const builtin = @import("builtin");
const std = @import("std");
const packing = @import("instance.zig");

pub const Handle = opaque {};
pub const Event = extern struct { kind: i32, width: u32, height: u32 };

extern "c" fn ju_window_open(title: [*:0]const u8, width: u32, height: u32) ?*Handle;
extern "c" fn ju_window_close(window: *Handle) void;
extern "c" fn ju_window_next_event(window: *Handle, event: *Event) c_int;
extern "c" fn ju_window_present(window: *Handle) void;
extern "c" fn ju_gpu_init(window: *Handle, shader: [*:0]const u8) c_int;
extern "c" fn ju_gpu_deinit(window: *Handle) void;
extern "c" fn ju_gpu_begin(window: *Handle, width: u32, height: u32, r: f32, g: f32, b: f32, a: f32) void;
extern "c" fn ju_gpu_glyph(window: *Handle, colored: c_int, x: u32, y: u32, w: u32, h: u32, bytes: [*]const u8) void;
extern "c" fn ju_gpu_image(window: *Handle, w: u32, h: u32, bytes: [*]const u8) c_int;
extern "c" fn ju_gpu_draw(window: *Handle, instances: [*]const packing.Instance, count: u32) void;

pub const Window = struct {
    handle: *Handle,
    extent: Extent,
    synchronized: bool = true,

    pub const Extent = struct { width: u16, height: u16 };
    pub const Options = struct {
        title: [:0]const u8 = "justui",
        width: u16 = 640,
        height: u16 = 480,
    };
    pub const WindowEvent = enum { redraw, resize, close };

    pub fn init(options: Options) !Window {
        if (options.width == 0 or options.height == 0) return error.InvalidWindowSize;
        const handle = ju_window_open(options.title.ptr, options.width, options.height) orelse return error.NativeWindowUnavailable;
        return .{ .handle = handle, .extent = .{ .width = options.width, .height = options.height } };
    }

    pub fn deinit(self: *Window) void {
        ju_window_close(self.handle);
        self.* = undefined;
    }

    pub fn nextEvent(self: *Window) WindowEvent {
        var event: Event = undefined;
        while (ju_window_next_event(self.handle, &event) != 0) {
            switch (event.kind) {
                1, 2 => {
                    if (event.width == 0 or event.height == 0) {
                        if (event.kind == 1) return .redraw;
                        continue;
                    }
                    self.extent = .{ .width = @intCast(@min(event.width, 65535)), .height = @intCast(@min(event.height, 65535)) };
                    return if (event.kind == 2) .resize else .redraw;
                },
                3 => return .close,
                else => {},
            }
        }
        return .close;
    }

    pub fn present(self: *Window) void {
        ju_window_present(self.handle);
    }

    pub fn graphicsSurface(self: *const Window) *Handle {
        return self.handle;
    }
};

pub const Backend = struct {
    window: *Handle,

    pub fn init(window: *Handle) !Backend {
        const shader = switch (builtin.os.tag) {
            .macos => @embedFile("metal.metal"),
            .windows => @embedFile("d3d11.hlsl"),
            else => @compileError("native graphics bridge only supports macOS and Windows"),
        };
        if (ju_gpu_init(window, shader) == 0) return error.NativeGpuInitializationFailed;
        return .{ .window = window };
    }

    pub fn deinit(self: *Backend) void {
        ju_gpu_deinit(self.window);
    }

    pub fn begin(self: *Backend, width: u32, height: u32, clear: [4]f32) void {
        ju_gpu_begin(self.window, width, height, clear[0], clear[1], clear[2], clear[3]);
    }

    pub fn uploadGlyph(self: *Backend, x: u32, y: u32, width: u32, height: u32, pixels: []const u8) void {
        self.upload(false, x, y, width, height, pixels);
    }

    pub fn uploadColorGlyph(self: *Backend, x: u32, y: u32, width: u32, height: u32, pixels: []const u8) void {
        self.upload(true, x, y, width, height, pixels);
    }

    fn upload(self: *Backend, rgba: bool, x: u32, y: u32, width: u32, height: u32, pixels: []const u8) void {
        if (width == 0 or height == 0 or x > packing.atlas_size or y > packing.atlas_size or
            width > packing.atlas_size - x or height > packing.atlas_size - y) return;
        if (pixels.len != @as(usize, width) * height * @as(usize, if (rgba) 4 else 1)) return;
        ju_gpu_glyph(self.window, @intFromBool(rgba), x, y, width, height, pixels.ptr);
    }

    pub fn uploadRGBA(self: *Backend, width: u32, height: u32, pixels: []const u8) !void {
        if (width == 0 or height == 0 or width > 8192 or height > 8192 or
            pixels.len != @as(usize, width) * height * 4) return error.InvalidImage;
        if (ju_gpu_image(self.window, width, height, pixels.ptr) == 0) return error.NativeGpuUploadFailed;
    }

    pub fn flush(self: *Backend, instances: []const packing.Instance) void {
        if (instances.len == 0 or instances.len > std.math.maxInt(u32)) return;
        ju_gpu_draw(self.window, instances.ptr, @intCast(instances.len));
    }
};
