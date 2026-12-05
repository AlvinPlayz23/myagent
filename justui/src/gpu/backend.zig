const instance = @import("instance.zig");
const builtin = @import("builtin");
const opengl = @import("opengl.zig");

pub const atlas_size = instance.atlas_size;
pub const color_atlas_size = instance.color_atlas_size;
pub const Instance = instance.Instance;

pub const OpenGLBackend = opengl.Backend;
pub const requires_surface = builtin.os.tag == .macos or builtin.os.tag == .windows;
pub const Backend = switch (builtin.os.tag) {
    .linux => OpenGLBackend,
    .macos, .windows => @import("native.zig").Backend,
    else => @compileError("unsupported graphics platform"),
};
