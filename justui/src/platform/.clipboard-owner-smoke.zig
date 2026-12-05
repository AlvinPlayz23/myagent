const std = @import("std");
const c = @cImport({ @cInclude("X11/Xlib.h"); @cInclude("X11/Xatom.h"); });
const XClipboard = @import("clipboard.zig").Clipboard(c);
pub fn main() !void {
    const display = c.XOpenDisplay(null) orelse return error.DisplayUnavailable;
    const window = c.XCreateSimpleWindow(display, c.XRootWindow(display, c.XDefaultScreen(display)), 0, 0, 1, 1, 0, 0, 0);
    var clipboard = try XClipboard.init(display, window);
    try clipboard.copy("café");
    while (true) {
        if (c.XPending(display) > 0) { var event: c.XEvent = undefined; _ = c.XNextEvent(display, &event); _ = clipboard.handle(&event); }
        else std.Thread.sleep(std.time.ns_per_ms);
    }
}
