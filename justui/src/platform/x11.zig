const std = @import("std");
const c = @cImport({
    @cInclude("X11/Xlib.h");
    @cInclude("X11/Xutil.h");
    @cInclude("X11/XKBlib.h");
    @cInclude("X11/keysym.h");
    @cInclude("GL/glx.h");
    @cInclude("GL/glxext.h");
});

pub const Point = struct { x: f32, y: f32 };
pub const Extent = struct { width: u16, height: u16 };
pub const Event = union(enum) {
    redraw,
    resize,
    pointer_move: Point,
    pointer_down: Point,
    pointer_up: Point,
    pointer_leave,
    focus_lost,
    tab: bool,
    activate,
    close,
};

pub const Options = struct {
    title: [:0]const u8 = "justui",
    width: u16 = 640,
    height: u16 = 480,
};

pub const Window = struct {
    display: *c.Display,
    handle: c.Window,
    colormap: c.Colormap,
    context: c.GLXContext,
    wm_protocols: c.Atom,
    wm_delete: c.Atom,
    extent: Extent,
    synchronized: bool,
    frame: std.time.Timer,
    activation_key: ?c_uint = null,
    detectable_repeat: bool,

    pub fn init(options: Options) !Window {
        if (options.width == 0 or options.height == 0) return error.InvalidWindowSize;
        const display = c.XOpenDisplay(null) orelse return error.X11DisplayUnavailable;
        errdefer _ = c.XCloseDisplay(display);
        const screen = c.XDefaultScreen(display);
        const root = c.XRootWindow(display, screen);
        var major: c_int = 0;
        var minor: c_int = 0;
        if (c.glXQueryVersion(display, &major, &minor) == 0 or major < 1 or
            (major == 1 and minor < 3)) return error.GLXUnavailable;

        const config_attrs = [_]c_int{
            c.GLX_X_RENDERABLE,  c.True,
            c.GLX_DRAWABLE_TYPE, c.GLX_WINDOW_BIT,
            c.GLX_RENDER_TYPE,   c.GLX_RGBA_BIT,
            c.GLX_X_VISUAL_TYPE, c.GLX_TRUE_COLOR,
            c.GLX_DOUBLEBUFFER,  c.True,
            c.GLX_RED_SIZE,      8,
            c.GLX_GREEN_SIZE,    8,
            c.GLX_BLUE_SIZE,     8,
            0,
        };
        var config_count: c_int = 0;
        const configs = c.glXChooseFBConfig(display, screen, &config_attrs, &config_count);
        if (configs == null) return error.NoGLFramebufferConfig;
        defer _ = c.XFree(@ptrCast(configs));
        if (config_count == 0) return error.NoGLFramebufferConfig;
        const config = configs[0];
        const visual = c.glXGetVisualFromFBConfig(display, config);
        if (visual == null) return error.NoGLVisual;
        defer _ = c.XFree(visual);

        const colormap = c.XCreateColormap(display, root, visual.*.visual, c.AllocNone);
        errdefer _ = c.XFreeColormap(display, colormap);
        var attrs = std.mem.zeroes(c.XSetWindowAttributes);
        attrs.colormap = colormap;
        attrs.event_mask = c.ExposureMask | c.StructureNotifyMask | c.FocusChangeMask |
            c.EnterWindowMask | c.LeaveWindowMask | c.PointerMotionMask |
            c.ButtonPressMask | c.ButtonReleaseMask | c.KeyPressMask | c.KeyReleaseMask;
        attrs.border_pixel = 0;
        const handle = c.XCreateWindow(display, root, 0, 0, options.width, options.height, 0, visual.*.depth, c.InputOutput, visual.*.visual, c.CWColormap | c.CWEventMask | c.CWBorderPixel, &attrs);
        if (handle == 0) return error.X11WindowCreationFailed;
        errdefer _ = c.XDestroyWindow(display, handle);

        const extensions = c.glXQueryExtensionsString(display, screen);
        if (!hasExtension(extensions, "GLX_ARB_create_context") or
            !hasExtension(extensions, "GLX_ARB_create_context_profile"))
            return error.OpenGLCoreProfileUnavailable;
        const create_context: c.PFNGLXCREATECONTEXTATTRIBSARBPROC =
            @ptrCast(c.glXGetProcAddressARB("glXCreateContextAttribsARB"));
        if (create_context == null) return error.OpenGLCoreProfileUnavailable;
        const context_attrs = [_]c_int{
            c.GLX_CONTEXT_MAJOR_VERSION_ARB, 3,
            c.GLX_CONTEXT_MINOR_VERSION_ARB, 3,
            c.GLX_CONTEXT_PROFILE_MASK_ARB,  c.GLX_CONTEXT_CORE_PROFILE_BIT_ARB,
            0,
        };
        const context = createCoreContext(display, config, create_context.?, &context_attrs) orelse
            return error.OpenGLCoreProfileUnavailable;
        errdefer c.glXDestroyContext(display, context);
        if (c.glXMakeCurrent(display, handle, context) == 0) return error.MakeContextCurrentFailed;
        errdefer _ = c.glXMakeCurrent(display, 0, null);

        const wm_protocols = c.XInternAtom(display, "WM_PROTOCOLS", c.False);
        var wm_delete = c.XInternAtom(display, "WM_DELETE_WINDOW", c.False);
        _ = c.XSetWMProtocols(display, handle, &wm_delete, 1);
        _ = c.XStoreName(display, handle, options.title.ptr);
        var detectable_repeat: c.Bool = c.False;
        _ = c.XkbSetDetectableAutoRepeat(display, c.True, &detectable_repeat);
        _ = c.XMapWindow(display, handle);
        _ = c.XFlush(display);
        return .{
            .display = display,
            .handle = handle,
            .colormap = colormap,
            .context = context,
            .wm_protocols = wm_protocols,
            .wm_delete = wm_delete,
            .extent = .{ .width = options.width, .height = options.height },
            .synchronized = setSwapInterval(display, handle, extensions),
            .frame = try std.time.Timer.start(),
            .detectable_repeat = detectable_repeat != c.False,
        };
    }

    pub fn deinit(self: *Window) void {
        _ = c.glXMakeCurrent(self.display, 0, null);
        c.glXDestroyContext(self.display, self.context);
        _ = c.XDestroyWindow(self.display, self.handle);
        _ = c.XFreeColormap(self.display, self.colormap);
        _ = c.XCloseDisplay(self.display);
    }

    pub fn present(self: *Window) void {
        if (!self.synchronized) {
            const step = std.time.ns_per_s / 60;
            std.Thread.sleep(step -| self.frame.read());
            self.frame.reset();
        }
        c.glXSwapBuffers(self.display, self.handle);
    }

    pub fn nextEvent(self: *Window) Event {
        while (true) {
            var event: c.XEvent = undefined;
            _ = c.XNextEvent(self.display, &event);
            switch (event.type) {
                c.Expose => if (event.xexpose.count == 0) return .redraw,
                c.ConfigureNotify => {
                    const width: u16 = @intCast(event.xconfigure.width);
                    const height: u16 = @intCast(event.xconfigure.height);
                    if (self.extent.width == width and self.extent.height == height) continue;
                    self.extent = .{ .width = width, .height = height };
                    return .resize;
                },
                c.EnterNotify => return .{ .pointer_move = point(event.xcrossing.x, event.xcrossing.y) },
                c.MotionNotify => return .{ .pointer_move = point(event.xmotion.x, event.xmotion.y) },
                c.LeaveNotify => return .pointer_leave,
                c.FocusOut => {
                    self.activation_key = null;
                    return .focus_lost;
                },
                c.ButtonPress, c.ButtonRelease => if (event.xbutton.button == c.Button1) {
                    const p = point(event.xbutton.x, event.xbutton.y);
                    return if (event.type == c.ButtonPress) .{ .pointer_down = p } else .{ .pointer_up = p };
                },
                c.KeyPress => {
                    switch (c.XLookupKeysym(&event.xkey, 0)) {
                        c.XK_Escape => return .close,
                        c.XK_Tab => return .{ .tab = event.xkey.state & c.ShiftMask != 0 },
                        c.XK_Return, c.XK_KP_Enter, c.XK_space => {
                            if (self.activation_key == null)
                                self.activation_key = event.xkey.keycode;
                        },
                        else => {},
                    }
                },
                c.KeyRelease => if (self.activation_key == event.xkey.keycode) {
                    if (!self.detectable_repeat and self.isRepeat(event.xkey)) continue;
                    self.activation_key = null;
                    return .activate;
                },
                c.ClientMessage => if (event.xclient.message_type == self.wm_protocols and
                    event.xclient.format == 32 and event.xclient.data.l[0] == self.wm_delete)
                    return .close,
                else => {},
            }
        }
    }

    fn isRepeat(self: *Window, key: c.XKeyEvent) bool {
        if (c.XEventsQueued(self.display, c.QueuedAfterReading) == 0) return false;
        var next: c.XEvent = undefined;
        _ = c.XPeekEvent(self.display, &next);
        return next.type == c.KeyPress and next.xkey.keycode == key.keycode and next.xkey.time == key.time;
    }
};

fn point(x: c_int, y: c_int) Point {
    return .{ .x = @floatFromInt(x), .y = @floatFromInt(y) };
}

// Context creation can fail asynchronously. justui owns Xlib on its event thread.
var context_failed = false;
fn contextError(_: ?*c.Display, _: [*c]c.XErrorEvent) callconv(.c) c_int {
    context_failed = true;
    return 0;
}

fn createCoreContext(display: *c.Display, config: c.GLXFBConfig, create: @typeInfo(c.PFNGLXCREATECONTEXTATTRIBSARBPROC).optional.child, attrs: [*]const c_int) c.GLXContext {
    _ = c.XSync(display, c.False);
    context_failed = false;
    const previous = c.XSetErrorHandler(contextError);
    defer _ = c.XSetErrorHandler(previous);
    const context = create(display, config, null, c.True, attrs);
    _ = c.XSync(display, c.False);
    if (!context_failed) return context;
    if (context != null) {
        c.glXDestroyContext(display, context);
        _ = c.XSync(display, c.False);
    }
    return null;
}

fn hasExtension(extensions: [*c]const u8, name: []const u8) bool {
    if (extensions == null) return false;
    var tokens = std.mem.tokenizeScalar(u8, std.mem.span(extensions), ' ');
    while (tokens.next()) |token| if (std.mem.eql(u8, token, name)) return true;
    return false;
}

fn setSwapInterval(display: *c.Display, window: c.Window, extensions: [*c]const u8) bool {
    if (hasExtension(extensions, "GLX_EXT_swap_control")) {
        const ext: c.PFNGLXSWAPINTERVALEXTPROC = @ptrCast(c.glXGetProcAddressARB("glXSwapIntervalEXT"));
        if (ext) |set| {
            set(display, window, 1);
            return true;
        }
    }
    if (hasExtension(extensions, "GLX_MESA_swap_control")) {
        const mesa: c.PFNGLXSWAPINTERVALMESAPROC = @ptrCast(c.glXGetProcAddressARB("glXSwapIntervalMESA"));
        if (mesa) |set| if (set(1) == 0) return true;
    }
    if (hasExtension(extensions, "GLX_SGI_swap_control")) {
        const sgi: c.PFNGLXSWAPINTERVALSGIPROC = @ptrCast(c.glXGetProcAddressARB("glXSwapIntervalSGI"));
        if (sgi) |set| if (set(1) == 0) return true;
    }
    return false;
}

test "GLX extension names match complete tokens" {
    try std.testing.expect(hasExtension("GLX_EXT_a GLX_EXT_abc", "GLX_EXT_a"));
    try std.testing.expect(!hasExtension("GLX_EXT_abc", "GLX_EXT_a"));
    try std.testing.expect(!hasExtension(null, "GLX_EXT_a"));
}
