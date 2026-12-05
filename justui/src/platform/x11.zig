const std = @import("std");
const c = @cImport({
    @cInclude("X11/Xlib.h");
    @cInclude("X11/Xutil.h");
    @cInclude("X11/XKBlib.h");
    @cInclude("X11/keysym.h");
    @cInclude("GL/glx.h");
    @cInclude("GL/glxext.h");
    @cInclude("locale.h");
});

const Clipboard = @import("clipboard.zig").Clipboard(c);
const Drop = @import("drop.zig").Drop(c);

pub const ClipboardCommand = enum { select_all, copy, cut, paste };
pub const ContextMenu = struct { point: Point, screen_x: i32, screen_y: i32 };

pub const Point = struct { x: f32, y: f32 };
pub const Extent = struct { width: u16, height: u16 };
pub const TextInput = struct {
    // The bytes are owned by Window and remain valid until its next nextEvent call.
    bytes: []const u8,

    pub fn slice(self: TextInput) []const u8 {
        return self.bytes;
    }
};
// x/y are pointer coordinates; lines is signed, with positive values scrolling down.
pub const Wheel = struct { x: f32, y: f32, lines: f32 };
pub const Event = union(enum) {
    redraw,
    resize,
    pointer_move: Point,
    pointer_down: Point,
    pointer_up: Point,
    wheel: Wheel,
    pointer_leave,
    focus_lost,
    focus_gained,
    moved,
    tab: bool,
    text_input: TextInput,
    clipboard_command: ClipboardCommand,
    clipboard_paste: []const u8,
    context_menu: ContextMenu,
    /// File paths are borrowed from the window until the next completed drop.
    files_dropped: []const []const u8,
    backspace,
    delete,
    left: bool,
    right: bool,
    home: bool,
    end: bool,
    page_up: bool,
    page_down: bool,
    activate,
    activate_space,
    close,
};

pub const Options = struct {
    title: [:0]const u8 = "justui",
    width: u16 = 640,
    height: u16 = 480,
    enable_clipboard: bool = false,
    enable_file_drop: bool = false,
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
    focused: bool = false,
    activation_is_space: bool = false,
    detectable_repeat: bool,
    input_method: ?c.XIM,
    input_context: ?c.XIC,
    clipboard: ?Clipboard,
    file_drop: ?Drop,
    text_buffer: []u8,

    pub fn init(options: Options) !Window {
        if (options.width == 0 or options.height == 0) return error.InvalidWindowSize;
        const locale_available = prepareInputLocale();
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
        const input = if (locale_available) createInputMethod(display, handle) else InputMethod{};
        errdefer closeInputMethod(input.input_method, input.input_context);
        var clipboard: ?Clipboard = if (options.enable_clipboard) try Clipboard.init(display, handle) else null;
        errdefer if (clipboard) |*value| value.deinit();
        var file_drop: ?Drop = if (options.enable_file_drop) try Drop.init(display, handle) else null;
        errdefer if (file_drop) |*value| value.deinit();
        const text_buffer = try std.heap.page_allocator.alloc(u8, 128);
        errdefer std.heap.page_allocator.free(text_buffer);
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
            .input_method = input.input_method,
            .input_context = input.input_context,
            .text_buffer = text_buffer,
            .clipboard = clipboard,
            .file_drop = file_drop,
        };
    }

    pub fn deinit(self: *Window) void {
        _ = c.glXMakeCurrent(self.display, 0, null);
        if (self.clipboard) |*clipboard| clipboard.deinit();
        if (self.file_drop) |*value| value.deinit();
        closeInputMethod(self.input_method, self.input_context);
        std.heap.page_allocator.free(self.text_buffer);
        c.glXDestroyContext(self.display, self.context);
        _ = c.XDestroyWindow(self.display, self.handle);
        _ = c.XFreeColormap(self.display, self.colormap);
        _ = c.XCloseDisplay(self.display);
    }

    pub fn requestFocus(self: *Window) void {
        var attrs: c.XWindowAttributes = undefined;
        if (c.XGetWindowAttributes(self.display, self.handle, &attrs) == 0 or attrs.map_state != c.IsViewable) return;
        _ = c.XSetInputFocus(self.display, self.handle, c.RevertToParent, c.CurrentTime);
        _ = c.XFlush(self.display);
    }

    pub fn screenOrigin(self: *const Window) struct { x: i32, y: i32 } {
        const root = c.XRootWindow(self.display, c.XDefaultScreen(self.display));
        var x: c_int = 0;
        var y: c_int = 0;
        var child: c.Window = 0;
        _ = c.XTranslateCoordinates(self.display, self.handle, root, 0, 0, &x, &y, &child);
        return .{ .x = x, .y = y };
    }

    pub fn copyTextToClipboard(self: *Window, value: []const u8) !void {
        if (self.clipboard) |*clipboard| return clipboard.copy(value);
        return error.ClipboardDisabled;
    }

    pub fn requestClipboardText(self: *Window) !void {
        if (self.clipboard) |*clipboard| return clipboard.requestPaste();
        return error.ClipboardDisabled;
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
        return (self.nextEventTimeout(null) catch unreachable).?;
    }

    pub fn nextEventTimeout(self: *Window, timeout_ms: ?u31) !?Event {
        var timer = if (timeout_ms != null) try std.time.Timer.start() else null;
        while (true) {
            if (timeout_ms) |timeout| {
                if (c.XPending(self.display) == 0) {
                    const remaining_ns = @as(u64, timeout) * std.time.ns_per_ms -| timer.?.read();
                    if (remaining_ns == 0) return null;
                    const ms: i32 = @intCast((remaining_ns + std.time.ns_per_ms - 1) / std.time.ns_per_ms);
                    var fds = [_]std.posix.pollfd{.{ .fd = c.XConnectionNumber(self.display), .events = std.posix.POLL.IN, .revents = 0 }};
                    if (try std.posix.poll(&fds, ms) == 0) return null;
                }
            }
            var event: c.XEvent = undefined;
            _ = c.XNextEvent(self.display, &event);
            if (self.clipboard) |*clipboard| switch (clipboard.handle(&event)) {
                .ignored => {},
                .paste => |value| return .{ .clipboard_paste = value },
                .handled, .selection_lost, .paste_failed => continue,
            };
            if (self.file_drop) |*value| switch (value.handle(&event)) {
                .none => {},
                .files => |files| return .{ .files_dropped = files },
                .consumed, .failed => continue,
            };
            if (self.input_context != null and c.XFilterEvent(&event, 0) != 0) continue;
            switch (event.type) {
                c.Expose => if (event.xexpose.count == 0) return .redraw,
                c.ConfigureNotify => {
                    const width: u16 = @intCast(event.xconfigure.width);
                    const height: u16 = @intCast(event.xconfigure.height);
                    if (self.extent.width == width and self.extent.height == height) return .moved;
                    self.extent = .{ .width = width, .height = height };
                    return .resize;
                },
                c.EnterNotify => return .{ .pointer_move = point(event.xcrossing.x, event.xcrossing.y) },
                c.MotionNotify => return .{ .pointer_move = point(event.xmotion.x, event.xmotion.y) },
                c.LeaveNotify => return .pointer_leave,
                c.FocusOut => {
                    if (self.input_context) |context| c.XUnsetICFocus(context);
                    self.focused = false;
                    self.activation_key = null;
                    self.activation_is_space = false;
                    return .focus_lost;
                },
                c.FocusIn => {
                    if (self.input_context) |context| c.XSetICFocus(context);
                    self.focused = true;
                    return .focus_gained;
                },
                c.MappingNotify => _ = c.XRefreshKeyboardMapping(&event.xmapping),
                c.ButtonPress => switch (event.xbutton.button) {
                    c.Button1 => {
                        const p = point(event.xbutton.x, event.xbutton.y);
                        return .{ .pointer_down = p };
                    },
                    c.Button4 => return .{ .wheel = .{ .x = @floatFromInt(event.xbutton.x), .y = @floatFromInt(event.xbutton.y), .lines = -1 } },
                    c.Button5 => return .{ .wheel = .{ .x = @floatFromInt(event.xbutton.x), .y = @floatFromInt(event.xbutton.y), .lines = 1 } },
                    else => {},
                },
                c.ButtonRelease => switch (event.xbutton.button) {
                    c.Button1 => return .{ .pointer_up = point(event.xbutton.x, event.xbutton.y) },
                    c.Button3 => return .{ .context_menu = .{
                        .point = point(event.xbutton.x, event.xbutton.y),
                        .screen_x = event.xbutton.x_root,
                        .screen_y = event.xbutton.y_root,
                    } },
                    else => {},
                },
                c.KeyPress => {
                    const symbol = c.XLookupKeysym(&event.xkey, 0);
                    if (self.clipboard != null and event.xkey.state & c.ControlMask != 0) {
                        const command: ?ClipboardCommand = switch (symbol) {
                            c.XK_a => .select_all,
                            c.XK_c => .copy,
                            c.XK_x => .cut,
                            c.XK_v => .paste,
                            else => null,
                        };
                        if (command) |action| return .{ .clipboard_command = action };
                    }
                    switch (symbol) {
                        c.XK_Escape => return .close,
                        c.XK_Tab => return .{ .tab = event.xkey.state & c.ShiftMask != 0 },
                        c.XK_Return, c.XK_KP_Enter => {
                            if (self.activation_key == null) {
                                self.activation_key = event.xkey.keycode;
                                self.activation_is_space = false;
                            }
                            continue;
                        },
                        c.XK_space => {
                            if (self.activation_key == null) {
                                self.activation_key = event.xkey.keycode;
                                self.activation_is_space = true;
                            }
                            if (self.lookupText(&event.xkey)) |input| return input;
                            continue;
                        },
                        c.XK_BackSpace => return .backspace,
                        c.XK_Delete => return .delete,
                        c.XK_Left, c.XK_KP_Left => return .{ .left = event.xkey.state & c.ShiftMask != 0 },
                        c.XK_Right, c.XK_KP_Right => return .{ .right = event.xkey.state & c.ShiftMask != 0 },
                        c.XK_Home, c.XK_KP_Home => return .{ .home = event.xkey.state & c.ShiftMask != 0 },
                        c.XK_End, c.XK_KP_End => return .{ .end = event.xkey.state & c.ShiftMask != 0 },
                        c.XK_Page_Up => return .{ .page_up = event.xkey.state & c.ShiftMask != 0 },
                        c.XK_Page_Down => return .{ .page_down = event.xkey.state & c.ShiftMask != 0 },
                        else => {},
                    }
                    if (self.lookupText(&event.xkey)) |input| return input;
                },
                c.KeyRelease => {
                    if (self.activation_key != event.xkey.keycode) continue;
                    if (!self.detectable_repeat and self.isRepeat(event.xkey)) continue;
                    const is_space = self.activation_is_space;
                    self.activation_key = null;
                    self.activation_is_space = false;
                    return if (is_space) .activate_space else .activate;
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

    fn lookupText(self: *Window, key: *c.XKeyEvent) ?Event {
        if (key.state & c.ControlMask != 0) return null;
        if (self.input_context) |context| {
            var symbol: c.KeySym = 0;
            var status: c.Status = 0;
            var count: c_int = 0;
            while (true) {
                count = c.Xutf8LookupString(context, key, self.text_buffer.ptr, @intCast(self.text_buffer.len), &symbol, &status);
                if (status != c.XBufferOverflow) break;
                if (count <= 0) return null;
                self.ensureTextCapacity(@intCast(count));
            }
            if (count <= 0 or (status != c.XLookupChars and status != c.XLookupBoth)) return null;
            return self.textEvent(@intCast(count));
        }

        var raw: [64]u8 = undefined;
        var symbol: c.KeySym = 0;
        const count = c.XLookupString(key, &raw, raw.len, &symbol, null);
        if (count > 0) {
            const chars = raw[0..@intCast(count)];
            if (std.unicode.utf8ValidateSlice(chars)) return self.copyText(chars);
        }
        if (keysymCodepoint(symbol)) |codepoint| {
            var encoded: [4]u8 = undefined;
            const length = std.unicode.utf8Encode(codepoint, &encoded) catch return null;
            return self.copyText(encoded[0..length]);
        }
        return null;
    }

    fn copyText(self: *Window, bytes: []const u8) Event {
        self.ensureTextCapacity(bytes.len);
        @memcpy(self.text_buffer[0..bytes.len], bytes);
        return self.textEvent(bytes.len);
    }

    fn textEvent(self: *Window, length: usize) Event {
        return .{ .text_input = .{ .bytes = self.text_buffer[0..length] } };
    }

    fn ensureTextCapacity(self: *Window, needed: usize) void {
        if (needed <= self.text_buffer.len) return;
        var capacity = self.text_buffer.len;
        while (capacity < needed) capacity = std.math.mul(usize, capacity, 2) catch needed;
        self.text_buffer = std.heap.page_allocator.realloc(self.text_buffer, capacity) catch
            @panic("unable to grow the X11 text input buffer");
    }
};

fn point(x: c_int, y: c_int) Point {
    return .{ .x = @floatFromInt(x), .y = @floatFromInt(y) };
}

const InputMethod = struct {
    input_method: ?c.XIM = null,
    input_context: ?c.XIC = null,
};

var locale_mutex: std.Thread.Mutex = .{};
var locale_initialized = false;
var locale_supported = false;

fn prepareInputLocale() bool {
    locale_mutex.lock();
    defer locale_mutex.unlock();
    if (!locale_initialized) {
        locale_initialized = true;
        locale_supported = c.setlocale(c.LC_CTYPE, "") != null;
    }
    return locale_supported and c.XSupportsLocale() != 0 and c.XSetLocaleModifiers("") != null;
}

fn createInputMethod(display: *c.Display, window: c.Window) InputMethod {
    const input_method = c.XOpenIM(display, null, null, null) orelse return .{};
    const input_context = c.XCreateIC(
        input_method,
        c.XNInputStyle,
        @as(c.XIMStyle, c.XIMPreeditNothing | c.XIMStatusNothing),
        c.XNClientWindow,
        window,
        c.XNFocusWindow,
        window,
        @as(?*anyopaque, null),
    ) orelse {
        _ = c.XCloseIM(input_method);
        return .{};
    };
    return .{ .input_method = input_method, .input_context = input_context };
}

fn closeInputMethod(input_method: ?c.XIM, input_context: ?c.XIC) void {
    if (input_context) |context| c.XDestroyIC(context);
    if (input_method) |method| _ = c.XCloseIM(method);
}

fn keysymCodepoint(symbol: c.KeySym) ?u21 {
    const value: u64 = @intCast(symbol);
    if ((value >= 0x20 and value <= 0x7e) or (value >= 0xa0 and value <= 0xff))
        return @intCast(value);
    if (value & 0xff00_0000 != 0x0100_0000) return null;
    const codepoint: u21 = @intCast(value & 0x00ff_ffff);
    if (codepoint == 0 or codepoint > 0x10ffff or (codepoint >= 0xd800 and codepoint <= 0xdfff) or
        (codepoint >= 0x7f and codepoint <= 0x9f)) return null;
    return codepoint;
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

test "text input exposes its committed bytes" {
    const input = TextInput{ .bytes = "é" };
    try std.testing.expectEqualStrings("é", input.slice());
}

test "Unicode keysyms map to Unicode scalar values" {
    try std.testing.expectEqual(@as(?u21, 'a'), keysymCodepoint(0x61));
    try std.testing.expectEqual(@as(?u21, 0x1f642), keysymCodepoint(0x0101f642));
    try std.testing.expectEqual(@as(?u21, null), keysymCodepoint(0x0100d800));
}
