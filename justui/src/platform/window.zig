const builtin = @import("builtin");
const impl = switch (builtin.os.tag) {
    .linux => @import("x11.zig"),
    else => @compileError("justui currently supports Linux/X11"),
};
pub const Window = impl.Window;
pub const Options = impl.Options;
pub const Point = impl.Point;
pub const WindowExtent = impl.Extent;
pub const Event = impl.Event;
