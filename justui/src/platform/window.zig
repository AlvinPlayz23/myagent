const builtin = @import("builtin");
const native = @import("../gpu/native.zig");
const impl = switch (builtin.os.tag) {
    .linux => @import("x11.zig"),
    .macos, .windows => native,
    else => @compileError("unsupported window platform"),
};
pub const Window = impl.Window;
pub const Options = if (impl == native) native.Window.Options else impl.Options;
pub const Point = impl.Point;
pub const WindowExtent = if (impl == native) native.Window.Extent else impl.Extent;
pub const TextInput = impl.TextInput;
pub const Wheel = impl.Wheel;
pub const Event = if (impl == native) native.Window.WindowEvent else impl.Event;
pub const ClipboardCommand = impl.ClipboardCommand;
