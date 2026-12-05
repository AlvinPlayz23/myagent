const std = @import("std");
const c = @cImport({ @cInclude("X11/Xlib.h"); @cInclude("X11/Xatom.h"); });
const XClipboard = @import("clipboard.zig").Clipboard(c);
pub fn main() !void {
    const display = c.XOpenDisplay(null) orelse return error.DisplayUnavailable;
    const window = c.XCreateSimpleWindow(display, c.XRootWindow(display, c.XDefaultScreen(display)), 0, 0, 1, 1, 0, 0, 0);
    var clipboard = try XClipboard.init(display, window);
    try clipboard.requestPaste();
    for (0..2000) |_| {
        if (c.XPending(display) > 0) {
            var event: c.XEvent = undefined; _ = c.XNextEvent(display, &event);
            switch (clipboard.handle(&event)) { .paste => |text| { std.debug.print("{s}", .{text}); return; }, .paste_failed => |failure| return std.debug.panic("paste failed: {s}", .{@tagName(failure)}), else => {} }
        } else std.Thread.sleep(std.time.ns_per_ms);
    }
    return error.PasteTimedOut;
}
