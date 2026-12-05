const GtkWidget = opaque {};
const GtkMenu = opaque {};
const GtkMenuItem = opaque {};
const GtkMenuShell = opaque {};
const GdkWindow = opaque {};

const GdkRectangle = extern struct {
    x: c_int,
    y: c_int,
    width: c_int,
    height: c_int,
};

const GCallback = ?*const fn () callconv(.c) void;

extern "gdk-3" fn gdk_set_allowed_backends(backends: [*:0]const u8) void;
extern "gdk-3" fn gdk_display_get_default() ?*anyopaque;
extern "gdk-3" fn gdk_x11_display_get_type() usize;
extern "gobject-2.0" fn g_type_check_instance_is_a(instance: *anyopaque, iface_type: usize) c_int;
extern "c" fn gtk_init_check(argc: ?*anyopaque, argv: ?*anyopaque) c_int;
extern "c" fn gtk_menu_new() ?*GtkWidget;
extern "c" fn gtk_menu_item_new_with_label(label: [*:0]const u8) ?*GtkWidget;
extern "c" fn gtk_menu_shell_append(menu_shell: *GtkMenuShell, child: *GtkWidget) void;
extern "c" fn gtk_widget_set_sensitive(widget: *GtkWidget, sensitive: c_int) void;
extern "c" fn gtk_widget_show_all(widget: *GtkWidget) void;
extern "c" fn gtk_widget_get_mapped(widget: *GtkWidget) c_int;
extern "c" fn gtk_widget_destroy(widget: *GtkWidget) void;
const gtk_abi = struct {
    extern "gtk-3" fn gtk_menu_popup_at_rect(
        menu: *GtkMenu,
        rect_window: *GdkWindow,
        rect: *const GdkRectangle,
        rect_anchor: c_int,
        menu_anchor: c_int,
        trigger_event: ?*anyopaque,
    ) void;
};
extern "c" fn gtk_main_iteration_do(blocking: c_int) c_int;
extern "c" fn gdk_get_default_root_window() ?*GdkWindow;
extern "c" fn g_object_ref_sink(instance: *anyopaque) ?*anyopaque;
extern "c" fn g_object_unref(instance: *anyopaque) void;
extern "c" fn g_signal_connect_data(
    instance: *anyopaque,
    detailed_signal: [*:0]const u8,
    c_handler: GCallback,
    data: ?*anyopaque,
    destroy_data: ?*const fn (?*anyopaque, ?*anyopaque) callconv(.c) void,
    connect_flags: c_uint,
) c_ulong;

pub const Action = enum {
    cut,
    copy,
    paste,
    select_all,
};

const MenuState = struct {
    action: ?Action = null,
    done: bool = false,
};

const ItemContext = struct {
    state: *MenuState,
    action: Action,
};

fn onActivate(_: ?*GtkMenuItem, user_data: ?*anyopaque) callconv(.c) void {
    const context: *ItemContext = @ptrCast(@alignCast(user_data orelse return));
    context.state.action = context.action;
    context.state.done = true;
}

fn onSelectionDone(_: ?*GtkMenuShell, user_data: ?*anyopaque) callconv(.c) void {
    const state: *MenuState = @ptrCast(@alignCast(user_data orelse return));
    state.done = true;
}

fn connectSignal(instance: *anyopaque, comptime name: [*:0]const u8, callback: anytype, user_data: *anyopaque) void {
    _ = g_signal_connect_data(
        @ptrCast(instance),
        name,
        @ptrCast(callback),
        user_data,
        null,
        0,
    );
}

/// Shows a GTK3 edit menu at a root-window screen coordinate on the GTK main thread.
/// Returns null when dismissed, and an error when GTK or the display is unavailable.
pub fn editMenu(screen_x: i32, screen_y: i32, can_copy: bool) !?Action {
    gdk_set_allowed_backends("x11");
    if (gtk_init_check(null, null) == 0) return error.GtkUnavailable;
    const display = gdk_display_get_default() orelse return error.NoDisplay;
    if (g_type_check_instance_is_a(display, gdk_x11_display_get_type()) == 0) return error.NotX11Display;

    const root = gdk_get_default_root_window() orelse return error.NoRootWindow;

    const menu = gtk_menu_new() orelse return error.GtkAllocationFailed;
    _ = g_object_ref_sink(@ptrCast(menu));
    defer {
        gtk_widget_destroy(menu);
        g_object_unref(@ptrCast(menu));
    }

    var state = MenuState{};
    var contexts = [_]ItemContext{
        .{ .state = &state, .action = .cut },
        .{ .state = &state, .action = .copy },
        .{ .state = &state, .action = .paste },
        .{ .state = &state, .action = .select_all },
    };

    connectSignal(@ptrCast(menu), "selection-done", &onSelectionDone, @ptrCast(&state));

    const labels = [_][*:0]const u8{ "Cut", "Copy", "Paste", "Select All" };
    for (labels, &contexts, 0..) |label, *context, index| {
        const item = gtk_menu_item_new_with_label(label) orelse return error.GtkAllocationFailed;
        gtk_menu_shell_append(@ptrCast(menu), item);
        if (index < 2) gtk_widget_set_sensitive(item, @intFromBool(can_copy));
        connectSignal(@ptrCast(item), "activate", &onActivate, @ptrCast(context));
    }

    gtk_widget_show_all(menu);
    const anchor = GdkRectangle{
        .x = screen_x,
        .y = screen_y,
        .width = 1,
        .height = 1,
    };
    gtk_abi.gtk_menu_popup_at_rect(
        @ptrCast(menu),
        root,
        &anchor,
        1,
        1,
        null,
    );
    if (gtk_widget_get_mapped(menu) == 0) return null;

    while (!state.done) {
        _ = gtk_main_iteration_do(1);
    }
    return state.action;
}
