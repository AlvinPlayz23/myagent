const c = @cImport({
    @cInclude("gtk/gtk.h");
});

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

fn onActivate(_: [*c]c.GtkMenuItem, user_data: ?*anyopaque) callconv(.c) void {
    const context: *ItemContext = @ptrCast(@alignCast(user_data orelse return));
    context.state.action = context.action;
    context.state.done = true;
}

fn onSelectionDone(_: [*c]c.GtkMenuShell, user_data: ?*anyopaque) callconv(.c) void {
    const state: *MenuState = @ptrCast(@alignCast(user_data orelse return));
    state.done = true;
}

fn connectSignal(instance: anytype, comptime name: [*:0]const u8, callback: anytype, user_data: *anyopaque) void {
    _ = c.g_signal_connect_data(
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
    if (c.gtk_init_check(null, null) == 0) return error.GtkUnavailable;

    const root = c.gdk_get_default_root_window();
    if (root == null) return error.NoRootWindow;

    const menu = c.gtk_menu_new();
    if (menu == null) return error.GtkAllocationFailed;
    _ = c.g_object_ref_sink(@ptrCast(menu));
    defer {
        c.gtk_widget_destroy(menu);
        c.g_object_unref(@ptrCast(menu));
    }

    var state = MenuState{};
    var contexts = [_]ItemContext{
        .{ .state = &state, .action = .cut },
        .{ .state = &state, .action = .copy },
        .{ .state = &state, .action = .paste },
        .{ .state = &state, .action = .select_all },
    };

    connectSignal(menu, "selection-done", &onSelectionDone, @ptrCast(&state));

    const labels = [_][*:0]const u8{ "Cut", "Copy", "Paste", "Select All" };
    for (labels, &contexts, 0..) |label, *context, index| {
        const item = c.gtk_menu_item_new_with_label(label);
        if (item == null) return error.GtkAllocationFailed;
        c.gtk_menu_shell_append(@ptrCast(menu), item);
        if (index < 2) c.gtk_widget_set_sensitive(item, @intFromBool(can_copy));
        connectSignal(item, "activate", &onActivate, @ptrCast(context));
    }

    c.gtk_widget_show_all(menu);
    var anchor = c.GdkRectangle{
        .x = screen_x,
        .y = screen_y,
        .width = 1,
        .height = 1,
    };
    c.gtk_menu_popup_at_rect(
        @ptrCast(menu),
        root,
        &anchor,
        c.GDK_GRAVITY_NORTH_WEST,
        c.GDK_GRAVITY_NORTH_WEST,
        null,
    );
    if (c.gtk_widget_get_mapped(menu) == 0) return null;

    while (!state.done) {
        _ = c.gtk_main_iteration_do(1);
    }
    return state.action;
}
