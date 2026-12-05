const instance = @import("instance.zig");
const opengl = @import("opengl.zig");

pub const atlas_size = instance.atlas_size;
pub const color_atlas_size = instance.color_atlas_size;
pub const Instance = instance.Instance;

pub const OpenGLBackend = opengl.Backend;
pub const Backend = OpenGLBackend;
