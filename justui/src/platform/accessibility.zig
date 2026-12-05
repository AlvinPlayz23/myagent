const std = @import("std");

const c = @cImport({
    @cInclude("gio/gio.h");
    @cInclude("atspi/atspi-constants.h");
});

pub const Rect = struct {
    x: i32 = 0,
    y: i32 = 0,
    width: i32 = 0,
    height: i32 = 0,
};

pub const Role = enum {
    alert,
    button,
    check_box,
    dialog,
    heading,
    image,
    label,
    link,
    list,
    list_item,
    menu,
    menu_item,
    page_tab,
    progress_bar,
    radio_button,
    slider,
    text,
    table,
    table_cell,
    table_row,
};

pub const State = struct {
    enabled: bool = true,
    sensitive: bool = true,
    visible: bool = true,
    showing: bool = true,
    focusable: bool = false,
    focused: bool = false,
    selected: bool = false,
    checked: bool = false,
};

pub const Selection = struct {
    start: usize,
    end: usize,
};

/// AT-SPI character offsets count Unicode scalar values; ranges are half-open.
pub const TextSnapshot = struct {
    bytes: []const u8,
    caret: usize = 0,
    selection: ?Selection = null,
    editable: bool = false,
};

pub const Value = struct {
    minimum: f64,
    maximum: f64,
    current: f64,
    step: f64,
};

/// Items are flat and ordered parent-before-child. A null parent means the main window.
pub const Item = struct {
    id: []const u8,
    parent: ?[]const u8 = null,
    role: Role,
    name: []const u8,
    description: []const u8 = "",
    bounds: Rect = .{},
    state: State = .{},
    /// Expose one action even when disabled; DoAction then returns false until enabled.
    action: bool = false,
    /// Text snapshot offsets, including caret and selection, use Unicode scalar positions.
    text: ?TextSnapshot = null,
    value: ?Value = null,
};

/// Queued request offsets use Unicode scalar indices and half-open text ranges.
/// Strings are owned by the receiver and must be released with deinit.
pub const Request = union(enum) {
    activate: []const u8,
    focus: []const u8,
    set_value: struct { id: []const u8, value: f64 },
    set_text: struct { id: []const u8, text: []const u8 },
    insert_text: struct { id: []const u8, offset: usize, text: []const u8 },
    delete_text: struct { id: []const u8, start: usize, end: usize },
    set_caret: struct { id: []const u8, offset: usize },
    set_selection: struct { id: []const u8, start: usize, end: usize },
    add_selection: struct { id: []const u8, start: usize, end: usize },
    remove_selection: struct { id: []const u8, index: usize },

    pub fn deinit(self: *Request, allocator: std.mem.Allocator) void {
        switch (self.*) {
            .activate, .focus => |id| allocator.free(id),
            .set_text => |request| {
                allocator.free(request.id);
                allocator.free(request.text);
            },
            .insert_text => |request| {
                allocator.free(request.id);
                allocator.free(request.text);
            },
            .set_value => |request| allocator.free(request.id),
            .delete_text => |request| allocator.free(request.id),
            .set_caret => |request| allocator.free(request.id),
            .set_selection => |request| allocator.free(request.id),
            .add_selection => |request| allocator.free(request.id),
            .remove_selection => |request| allocator.free(request.id),
        }
        self.* = undefined;
    }
};

pub const request_queue_capacity = 64;

const root_path = "/org/a11y/atspi/accessible/root";
const window_path = root_path ++ "/window";
const null_path = "/org/a11y/atspi/null";
const atspi_event = "org.a11y.atspi.Event.Object";

const introspection_xml =
    "<node>" ++
    "<interface name='org.a11y.atspi.Accessible'>" ++
    "<method name='GetChildAtIndex'><arg type='i' direction='in'/><arg type='(so)' direction='out'/></method>" ++
    "<method name='GetChildren'><arg type='a(so)' direction='out'/></method>" ++
    "<method name='GetIndexInParent'><arg type='i' direction='out'/></method>" ++
    "<method name='GetRole'><arg type='u' direction='out'/></method>" ++
    "<method name='GetRoleName'><arg type='s' direction='out'/></method>" ++
    "<method name='GetLocalizedRoleName'><arg type='s' direction='out'/></method>" ++
    "<method name='GetState'><arg type='au' direction='out'/></method>" ++
    "<method name='GetAttributes'><arg type='a{ss}' direction='out'/></method>" ++
    "<method name='GetRelationSet'><arg type='a(ua(so))' direction='out'/></method>" ++
    "<method name='GetApplication'><arg type='(so)' direction='out'/></method>" ++
    "<method name='GetInterfaces'><arg type='as' direction='out'/></method>" ++
    "<property name='version' type='u' access='read'/>" ++
    "<property name='Name' type='s' access='read'/>" ++
    "<property name='Description' type='s' access='read'/>" ++
    "<property name='Parent' type='(so)' access='read'/>" ++
    "<property name='ChildCount' type='i' access='read'/>" ++
    "<property name='Locale' type='s' access='read'/>" ++
    "<property name='AccessibleId' type='s' access='read'/>" ++
    "<property name='HelpText' type='s' access='read'/>" ++
    "</interface>" ++
    "<interface name='org.a11y.atspi.Application'>" ++
    "<method name='GetLocale'><arg type='u' direction='in'/><arg type='s' direction='out'/></method>" ++
    "<method name='GetApplicationBusAddress'><arg type='s' direction='out'/></method>" ++
    "<property name='ToolkitName' type='s' access='read'/>" ++
    "<property name='ToolkitVersion' type='s' access='read'/>" ++
    "<property name='Version' type='s' access='read'/>" ++
    "<property name='AtspiVersion' type='s' access='read'/>" ++
    "<property name='InterfaceVersion' type='u' access='read'/>" ++
    "<property name='Id' type='i' access='readwrite'/>" ++
    "</interface>" ++
    "<interface name='org.a11y.atspi.Component'>" ++
    "<method name='Contains'><arg type='i' direction='in'/><arg type='i' direction='in'/><arg type='u' direction='in'/><arg type='b' direction='out'/></method>" ++
    "<method name='GetAccessibleAtPoint'><arg type='i' direction='in'/><arg type='i' direction='in'/><arg type='u' direction='in'/><arg type='(so)' direction='out'/></method>" ++
    "<method name='GrabFocus'><arg type='b' direction='out'/></method>" ++
    "<method name='GetExtents'><arg type='u' direction='in'/><arg type='(iiii)' direction='out'/></method>" ++
    "<method name='GetPosition'><arg type='u' direction='in'/><arg type='i' direction='out'/><arg type='i' direction='out'/></method>" ++
    "<method name='GetSize'><arg type='i' direction='out'/><arg type='i' direction='out'/></method>" ++
    "<method name='GetLayer'><arg type='u' direction='out'/></method>" ++
    "<method name='GetMDIZOrder'><arg type='n' direction='out'/></method>" ++
    "<method name='GrabFocus'><arg type='b' direction='out'/></method>" ++
    "<method name='GetAlpha'><arg type='d' direction='out'/></method>" ++
    "</interface>" ++
    "<interface name='org.a11y.atspi.Text'>" ++
    "<method name='GetText'><arg name='startOffset' type='i' direction='in'/><arg name='endOffset' type='i' direction='in'/><arg name='text' type='s' direction='out'/></method>" ++
    "<method name='SetCaretOffset'><arg name='offset' type='i' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "<method name='GetNSelections'><arg name='nSelections' type='i' direction='out'/></method>" ++
    "<method name='GetSelection'><arg name='selectionNum' type='i' direction='in'/><arg name='startOffset' type='i' direction='out'/><arg name='endOffset' type='i' direction='out'/></method>" ++
    "<method name='SetSelection'><arg name='selectionNum' type='i' direction='in'/><arg name='startOffset' type='i' direction='in'/><arg name='endOffset' type='i' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "<method name='AddSelection'><arg name='startOffset' type='i' direction='in'/><arg name='endOffset' type='i' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "<method name='RemoveSelection'><arg name='selectionNum' type='i' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "<property name='CharacterCount' type='i' access='read'/>" ++
    "<property name='CaretOffset' type='i' access='read'/>" ++
    "</interface>" ++
    "<interface name='org.a11y.atspi.EditableText'>" ++
    "<method name='SetTextContents'><arg name='newContents' type='s' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "<method name='InsertText'><arg name='position' type='i' direction='in'/><arg name='text' type='s' direction='in'/><arg name='length' type='i' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "<method name='DeleteText'><arg name='startPos' type='i' direction='in'/><arg name='endPos' type='i' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "</interface>" ++
    "<interface name='org.a11y.atspi.Value'>" ++
    "<property name='version' type='u' access='read'/>" ++
    "<property name='MinimumValue' type='d' access='read'/>" ++
    "<property name='MaximumValue' type='d' access='read'/>" ++
    "<property name='MinimumIncrement' type='d' access='read'/>" ++
    "<property name='CurrentValue' type='d' access='readwrite'/>" ++
    "<property name='Text' type='s' access='read'/>" ++
    "</interface>" ++
    "<interface name='org.a11y.atspi.Action'>" ++
    "<method name='GetName'><arg name='index' type='i' direction='in'/><arg name='name' type='s' direction='out'/></method>" ++
    "<method name='GetDescription'><arg name='index' type='i' direction='in'/><arg name='description' type='s' direction='out'/></method>" ++
    "<method name='GetKeyBinding'><arg name='index' type='i' direction='in'/><arg name='keyBinding' type='s' direction='out'/></method>" ++
    "<method name='GetLocalizedName'><arg name='index' type='i' direction='in'/><arg name='name' type='s' direction='out'/></method>" ++
    "<method name='DoAction'><arg name='index' type='i' direction='in'/><arg name='success' type='b' direction='out'/></method>" ++
    "<property name='NActions' type='i' access='read'/>" ++
    "</interface></node>";

pub const Bridge = struct {
    allocator: std.mem.Allocator,
    connection: ?*c.GDBusConnection = null,
    session_connection: ?*c.GDBusConnection = null,
    context: ?*c.GMainContext = null,
    loop: ?*c.GMainLoop = null,
    thread: ?*c.GThread = null,
    node_info: ?*c.GDBusNodeInfo = null,
    unique_name: [:0]const u8 = "",
    bus_address: [:0]const u8 = "",
    title: []const u8 = &.{},
    window_bounds: Rect = .{},
    items_arena: std.heap.ArenaAllocator,
    queued_requests: [request_queue_capacity]?Request = [_]?Request{null} ** request_queue_capacity,
    request_head: usize = 0,
    request_count: usize = 0,
    items: []const Item = &.{},
    paths: []const [:0]u8 = &.{},
    base_registrations: [4]c.guint = .{ 0, 0, 0, 0 },
    item_registrations: std.ArrayList(c.guint) = .empty,
    app_id: i32 = 0,
    mutex: c.GMutex = std.mem.zeroes(c.GMutex),

    /// Connects to the active AT-SPI bus and registers an application/window root.
    pub fn init(allocator: std.mem.Allocator, title: []const u8) !*Bridge {
        const self = try allocator.create(Bridge);
        self.* = .{
            .allocator = allocator,
            .items_arena = std.heap.ArenaAllocator.init(allocator),
        };
        c.g_mutex_init(&self.mutex);
        errdefer self.deinit();
        self.title = try allocator.dupe(u8, title);

        var err: ?*c.GError = null;
        self.session_connection = c.g_bus_get_sync(c.G_BUS_TYPE_SESSION, null, &err);
        if (self.session_connection == null) return failGError(&err);
        const address_reply = c.g_dbus_connection_call_sync(
            self.session_connection,
            "org.a11y.Bus",
            "/org/a11y/bus",
            "org.a11y.Bus",
            "GetAddress",
            null,
            c.G_VARIANT_TYPE("(s)"),
            c.G_DBUS_CALL_FLAGS_NONE,
            5000,
            null,
            &err,
        ) orelse return failGError(&err);
        defer c.g_variant_unref(address_reply);
        var address: [*c]const u8 = null;
        c.g_variant_get(address_reply, "(&s)", &address);
        self.bus_address = try allocator.dupeZ(u8, std.mem.span(address));

        self.connection = c.g_dbus_connection_new_for_address_sync(
            address,
            c.G_DBUS_CONNECTION_FLAGS_AUTHENTICATION_CLIENT | c.G_DBUS_CONNECTION_FLAGS_MESSAGE_BUS_CONNECTION,
            null,
            null,
            &err,
        );
        if (self.connection == null) return failGError(&err);
        self.node_info = c.g_dbus_node_info_new_for_xml(introspection_xml, &err);
        if (self.node_info == null) return failGError(&err);
        const unique = c.g_dbus_connection_get_unique_name(self.connection);
        if (unique == null) return error.AccessibilityUnavailable;
        self.unique_name = try allocator.dupeZ(u8, std.mem.span(unique));
        self.context = c.g_main_context_new();
        if (self.context == null) return error.OutOfMemory;
        self.loop = c.g_main_loop_new(self.context, 0);
        if (self.loop == null) return error.OutOfMemory;

        {
            c.g_main_context_push_thread_default(self.context);
            defer c.g_main_context_pop_thread_default(self.context);
            try self.registerBaseObjects();
        }
        self.thread = c.g_thread_new("justui-atspi", runLoop, self);
        if (self.thread == null) return error.OutOfMemory;
        try self.embed();
        return self;
    }

    pub fn deinit(self: *Bridge) void {
        c.g_mutex_lock(&self.mutex);
        self.unregisterItems();
        if (self.connection) |conn| for (self.base_registrations) |id| {
            if (id != 0) _ = c.g_dbus_connection_unregister_object(conn, id);
        };
        c.g_mutex_unlock(&self.mutex);
        if (self.thread) |thread| {
            const source = c.g_idle_source_new();
            c.g_source_set_callback(source, stopLoop, self.loop, null);
            _ = c.g_source_attach(source, self.context);
            c.g_source_unref(source);
            _ = c.g_thread_join(thread);
        }
        self.deinitPartial();
        self.allocator.destroy(self);
    }

    /// Replaces the accessible children. IDs are stable ASCII path segments; parent IDs must come first.
    pub fn setItems(self: *Bridge, items: []const Item) !void {
        c.g_mutex_lock(&self.mutex);
        defer c.g_mutex_unlock(&self.mutex);

        var next_arena = std.heap.ArenaAllocator.init(self.allocator);
        var committed = false;
        defer if (!committed) next_arena.deinit();
        const a = next_arena.allocator();
        const next = try cloneItems(a, items);
        const next_paths = try a.alloc([:0]u8, next.len);
        for (next, 0..) |item, i| {
            if (!validId(item.id)) return error.InvalidItemId;
            if (item.parent) |parent| {
                var found = false;
                for (next[0..i]) |previous| if (std.mem.eql(u8, previous.id, parent)) {
                    found = true;
                    break;
                };
                if (!found) return error.InvalidParent;
            }
            for (next[0..i]) |previous| if (std.mem.eql(u8, previous.id, item.id)) return error.DuplicateItemId;
            if (item.action and !supportsAction(item.role)) return error.InvalidActionRole;
            if (item.value) |v| if (!validValue(v) or item.role != .slider) return error.InvalidValue;
            if (item.text) |text| {
                if (!validTextSnapshot(text)) return error.InvalidTextSnapshot;
                if (text.editable and item.role != .text) return error.InvalidEditableTextRole;
            }
            next_paths[i] = try std.fmt.allocPrintSentinel(a, "{s}/item_{s}", .{ window_path, item.id }, 0);
        }

        if (self.canRefreshInPlace(next)) {
            var old_arena = self.items_arena;
            const old_items = self.items;
            self.items_arena = next_arena;
            self.items = next;
            self.paths = next_paths;
            committed = true;
            self.emitStableUpdates(old_items);
            old_arena.deinit();
            return;
        }

        try self.item_registrations.ensureTotalCapacity(self.allocator, next.len * 6);
        self.emitRemovedItems();
        self.unregisterItems();
        self.items_arena.deinit();
        self.items_arena = next_arena;
        self.items = next;
        self.paths = next_paths;
        committed = true;
        errdefer {
            self.unregisterItems();
            self.items_arena.deinit();
            self.items_arena = std.heap.ArenaAllocator.init(self.allocator);
            self.items = &.{};
        }
        for (self.paths) |path| {
            _ = try self.registerInterface(path.ptr, "org.a11y.atspi.Accessible", true);
            _ = try self.registerInterface(path.ptr, "org.a11y.atspi.Component", true);
            const item = self.items[self.findIndex(path.ptr).?];
            if (item.text != null) _ = try self.registerInterface(path.ptr, "org.a11y.atspi.Text", true);
            if (if (item.text) |text| text.editable else false)
                _ = try self.registerInterface(path.ptr, "org.a11y.atspi.EditableText", true);
            if (item.action) _ = try self.registerInterface(path.ptr, "org.a11y.atspi.Action", true);
            if (item.value != null) _ = try self.registerInterface(path.ptr, "org.a11y.atspi.Value", true);
        }
        self.emitAddedItems();
    }

    fn canRefreshInPlace(self: *const Bridge, next: []const Item) bool {
        if (self.items.len != next.len) return false;
        for (self.items, next) |old, new| {
            if (!std.mem.eql(u8, old.id, new.id) or !sameParent(old.parent, new.parent)) return false;
            if ((old.value != null) != (new.value != null)) return false;
            if ((old.text != null) != (new.text != null) or old.action != new.action) return false;
            if ((if (old.text) |text| text.editable else false) != (if (new.text) |text| text.editable else false)) return false;
        }
        return true;
    }

    fn emitStableUpdates(self: *Bridge, old_items: []const Item) void {
        for (old_items, self.items, self.paths) |old, new, path| {
            if (old.text) |old_text| if (new.text) |new_text| {
                self.emitTextChanges(path.ptr, old_text.bytes, new_text.bytes);
                if (old_text.caret != new_text.caret) {
                    self.emitEvent(path.ptr, "TextCaretMoved", "", @intCast(new_text.caret), 0, newString(""));
                }
                if (!std.meta.eql(old_text.selection, new_text.selection)) {
                    self.emitEvent(path.ptr, "TextSelectionChanged", "", 0, 0, newString(""));
                }
            };
            if (old.value) |old_value| if (new.value) |new_value| {
                if (old_value.current != new_value.current)
                    self.emitEvent(path.ptr, "PropertyChange", "accessible-value", 0, 0, c.g_variant_new_double(new_value.current).?);
            };
            if (old.state.focused != new.state.focused) {
                self.emitEvent(path.ptr, "StateChanged", "focused", @as(i32, @intFromBool(new.state.focused)), 0, newString(""));
            }
            if (old.state.checked != new.state.checked) {
                self.emitEvent(path.ptr, "StateChanged", "checked", @as(i32, @intFromBool(new.state.checked)), 0, newString(""));
            }
            if (old.state.enabled != new.state.enabled) {
                self.emitEvent(path.ptr, "StateChanged", "enabled", @as(i32, @intFromBool(new.state.enabled)), 0, newString(""));
            }
        }
    }

    fn emitTextChanges(self: *Bridge, path: [*:0]const u8, old: []const u8, new: []const u8) void {
        const difference = textDifference(old, new) orelse return;
        const offset: i32 = @intCast(difference.offset);
        if (difference.removed.len > 0) {
            self.emitEvent(path, "TextChanged", "delete", offset, @intCast(scalarCount(difference.removed).?), newString(difference.removed));
        }
        if (difference.inserted.len > 0) {
            self.emitEvent(path, "TextChanged", "insert", offset, @intCast(scalarCount(difference.inserted).?), newString(difference.inserted));
        }
    }

    fn emitEvent(
        self: *Bridge,
        path: [*:0]const u8,
        signal: [*:0]const u8,
        detail: [*:0]const u8,
        detail1: i32,
        detail2: i32,
        data: *c.GVariant,
    ) void {
        const parameters = eventParameters(detail, detail1, detail2, data) catch return;
        var err: ?*c.GError = null;
        _ = c.g_dbus_connection_emit_signal(
            self.connection,
            null,
            path,
            atspi_event,
            signal,
            parameters,
            &err,
        );
        clearGError(&err);
    }

    /// Transfers one owned AT-SPI request to the caller; deinit it with the bridge allocator.
    pub fn takeRequest(self: *Bridge) ?Request {
        c.g_mutex_lock(&self.mutex);
        defer c.g_mutex_unlock(&self.mutex);
        if (self.request_count == 0) return null;
        const request = self.queued_requests[self.request_head].?;
        self.queued_requests[self.request_head] = null;
        self.request_head = (self.request_head + 1) % request_queue_capacity;
        self.request_count -= 1;
        return request;
    }

    /// Coordinates are the main window's screen-space origin and size.
    pub fn setWindowBounds(self: *Bridge, bounds: Rect) void {
        c.g_mutex_lock(&self.mutex);
        self.window_bounds = bounds;
        c.g_mutex_unlock(&self.mutex);
    }

    /// Iterates GLib's default context when the host uses a single-threaded event loop.
    pub fn pump(self: *Bridge) void {
        _ = self;
        while (c.g_main_context_iteration(null, 0) != 0) {}
    }

    fn deinitPartial(self: *Bridge) void {
        self.items_arena.deinit();
        for (&self.queued_requests) |*slot| {
            if (slot.*) |*request| request.deinit(self.allocator);
            slot.* = null;
        }
        self.item_registrations.deinit(self.allocator);
        if (self.unique_name.len != 0) self.allocator.free(self.unique_name);
        if (self.bus_address.len != 0) self.allocator.free(self.bus_address);
        self.allocator.free(self.title);
        if (self.node_info) |info| c.g_dbus_node_info_unref(info);
        if (self.connection) |conn| c.g_object_unref(conn);
        if (self.session_connection) |conn| c.g_object_unref(conn);
        if (self.loop) |loop| c.g_main_loop_unref(loop);
        if (self.context) |context| c.g_main_context_unref(context);
        c.g_mutex_clear(&self.mutex);
    }

    fn registerBaseObjects(self: *Bridge) !void {
        self.base_registrations[0] = try self.registerInterface(root_path, "org.a11y.atspi.Accessible", false);
        self.base_registrations[1] = try self.registerInterface(root_path, "org.a11y.atspi.Application", false);
        self.base_registrations[2] = try self.registerInterface(window_path, "org.a11y.atspi.Accessible", false);
        self.base_registrations[3] = try self.registerInterface(window_path, "org.a11y.atspi.Component", false);
    }

    fn registerInterface(self: *Bridge, path: [*:0]const u8, interface_name: [*:0]const u8, track: bool) !c.guint {
        var err: ?*c.GError = null;
        const info = c.g_dbus_node_info_lookup_interface(self.node_info, interface_name) orelse return error.InvalidIntrospection;
        const registration = c.g_dbus_connection_register_object(self.connection, path, info, &vtable, self, null, &err);
        if (registration == 0) return failGError(&err);
        if (track) self.item_registrations.appendAssumeCapacity(registration);
        return registration;
    }

    fn unregisterItems(self: *Bridge) void {
        if (self.connection) |conn| for (self.item_registrations.items) |registration| {
            _ = c.g_dbus_connection_unregister_object(conn, registration);
        };
        self.item_registrations.clearRetainingCapacity();
        self.paths = &.{};
    }

    fn embed(self: *Bridge) !void {
        var err: ?*c.GError = null;
        const reply = c.g_dbus_connection_call_sync(
            self.connection,
            "org.a11y.atspi.Registry",
            root_path,
            "org.a11y.atspi.Socket",
            "Embed",
            c.g_variant_new("((so))", self.unique_name.ptr, root_path),
            c.G_VARIANT_TYPE("((so))"),
            c.G_DBUS_CALL_FLAGS_NONE,
            5000,
            null,
            &err,
        ) orelse return failGError(&err);
        c.g_variant_unref(reply);
    }

    fn emitRemovedItems(self: *Bridge) void {
        var i = self.items.len;
        while (i > 0) {
            i -= 1;
            self.emitChildEvent(i, "remove");
        }
    }

    fn emitAddedItems(self: *Bridge) void {
        for (self.items, 0..) |_, i| self.emitChildEvent(i, "add");
    }

    fn emitChildEvent(self: *Bridge, index: usize, operation: [*:0]const u8) void {
        const item = self.items[index];
        const parent = if (item.parent) |parent_id| self.pathForId(parent_id) orelse window_path else window_path;
        const empty = emptyArray("a{sv}") catch return;
        var err: ?*c.GError = null;
        const event = c.g_variant_new(
            "(sii@v@a{sv})",
            operation,
            self.siblingIndex(index),
            @as(c.gint, 0),
            c.g_variant_new_variant(c.g_variant_new("(so)", self.unique_name.ptr, self.paths[index].ptr)),
            empty,
        );
        _ = c.g_dbus_connection_emit_signal(self.connection, null, parent, atspi_event, "ChildrenChanged", event, &err);
        clearGError(&err);
    }

    fn pathForId(self: *const Bridge, id: []const u8) ?[*:0]const u8 {
        for (self.items, 0..) |item, i| if (std.mem.eql(u8, item.id, id)) return self.paths[i].ptr;
        return null;
    }

    fn findIndex(self: *const Bridge, path: [*c]const u8) ?usize {
        const requested = std.mem.span(path);
        for (self.paths, 0..) |candidate, i| if (std.mem.eql(u8, requested, candidate)) return i;
        return null;
    }

    fn siblingIndex(self: *const Bridge, index: usize) i32 {
        var count: i32 = 0;
        for (self.items[0..index]) |item| if (sameParent(item.parent, self.items[index].parent)) {
            count += 1;
        };
        return count;
    }

    fn childCount(self: *const Bridge, path: [*c]const u8) i32 {
        if (std.mem.eql(u8, std.mem.span(path), root_path)) return 1;
        var count: i32 = 0;
        if (std.mem.eql(u8, std.mem.span(path), window_path)) {
            for (self.items) |item| if (item.parent == null) {
                count += 1;
            };
        } else if (self.findIndex(path)) |parent_index| {
            for (self.items) |item| if (item.parent) |parent_id| {
                if (std.mem.eql(u8, parent_id, self.items[parent_index].id)) count += 1;
            };
        }
        return count;
    }

    fn childPath(self: *const Bridge, path: [*c]const u8, requested_index: usize) ?[*:0]const u8 {
        if (std.mem.eql(u8, std.mem.span(path), root_path)) return if (requested_index == 0) window_path else null;
        var index: usize = 0;
        if (std.mem.eql(u8, std.mem.span(path), window_path)) {
            for (self.items, 0..) |item, i| if (item.parent == null) {
                if (index == requested_index) return self.paths[i].ptr;
                index += 1;
            };
        } else if (self.findIndex(path)) |parent_index| {
            for (self.items, 0..) |item, i| if (item.parent) |parent_id| {
                if (std.mem.eql(u8, parent_id, self.items[parent_index].id)) {
                    if (index == requested_index) return self.paths[i].ptr;
                    index += 1;
                }
            };
        }
        return null;
    }

    fn parentPath(self: *const Bridge, path: [*c]const u8) [*:0]const u8 {
        if (std.mem.eql(u8, std.mem.span(path), root_path)) return null_path;
        if (std.mem.eql(u8, std.mem.span(path), window_path)) return root_path;
        if (self.findIndex(path)) |index| {
            if (self.items[index].parent) |parent_id| return self.pathForId(parent_id) orelse window_path;
        }
        return window_path;
    }

    fn getIndexInParent(self: *const Bridge, path: [*c]const u8) i32 {
        if (std.mem.eql(u8, std.mem.span(path), root_path)) return -1;
        if (std.mem.eql(u8, std.mem.span(path), window_path)) return 0;
        const index = self.findIndex(path) orelse return -1;
        return self.siblingIndex(index);
    }

    fn nameFor(self: *const Bridge, path: [*c]const u8) []const u8 {
        if (std.mem.eql(u8, std.mem.span(path), root_path) or std.mem.eql(u8, std.mem.span(path), window_path)) return self.title;
        if (self.findIndex(path)) |i| return self.items[i].name;
        return "";
    }

    fn descriptionFor(self: *const Bridge, path: [*c]const u8) []const u8 {
        if (self.findIndex(path)) |i| return self.items[i].description;
        return "";
    }

    fn idFor(self: *const Bridge, path: [*c]const u8) []const u8 {
        if (std.mem.eql(u8, std.mem.span(path), root_path)) return "application";
        if (std.mem.eql(u8, std.mem.span(path), window_path)) return "window";
        if (self.findIndex(path)) |i| return self.items[i].id;
        return "";
    }

    fn roleFor(self: *const Bridge, path: [*c]const u8) c.guint {
        if (std.mem.eql(u8, std.mem.span(path), root_path)) return c.ATSPI_ROLE_APPLICATION;
        if (std.mem.eql(u8, std.mem.span(path), window_path)) return c.ATSPI_ROLE_WINDOW;
        if (self.findIndex(path)) |i| return roleValue(self.items[i].role);
        return c.ATSPI_ROLE_INVALID;
    }

    fn stateFor(self: *const Bridge, path: [*c]const u8) State {
        if (self.findIndex(path)) |i| return self.items[i].state;
        return .{};
    }

    fn rectFor(self: *const Bridge, path: [*c]const u8, coord: u32) Rect {
        const is_window = std.mem.eql(u8, std.mem.span(path), window_path);
        var rect = Rect{};
        if (is_window) {
            rect = self.window_bounds;
        } else if (self.findIndex(path)) |start| {
            rect.width = self.items[start].bounds.width;
            rect.height = self.items[start].bounds.height;
            var current: ?usize = start;
            while (current) |i| {
                rect.x += self.items[i].bounds.x;
                rect.y += self.items[i].bounds.y;
                if (self.items[i].parent) |parent_id| {
                    current = null;
                    for (self.items, 0..) |candidate, parent_index| if (std.mem.eql(u8, candidate.id, parent_id)) {
                        current = parent_index;
                        break;
                    };
                } else {
                    rect.x += self.window_bounds.x;
                    rect.y += self.window_bounds.y;
                    current = null;
                }
            }
        }
        if (coord == 1) {
            rect.x -= self.window_bounds.x;
            rect.y -= self.window_bounds.y;
        }
        return rect;
    }

    fn methodCall(
        connection: ?*c.GDBusConnection,
        sender: [*c]const u8,
        object_path: [*c]const u8,
        interface_name: [*c]const u8,
        method_name: [*c]const u8,
        parameters: ?*c.GVariant,
        invocation: ?*c.GDBusMethodInvocation,
        user_data: ?*anyopaque,
    ) callconv(.c) void {
        _ = connection;
        _ = sender;
        const self: *Bridge = @ptrCast(@alignCast(user_data.?));
        c.g_mutex_lock(&self.mutex);
        defer c.g_mutex_unlock(&self.mutex);
        const path = object_path;
        const iface = std.mem.span(interface_name);
        const method = std.mem.span(method_name);
        const args = parameters.?;
        const call = invocation.?;
        if (std.mem.eql(u8, iface, "org.a11y.atspi.Text")) {
            return self.textCall(path, method, args, call);
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.EditableText")) {
            return self.editableTextCall(path, method, args, call);
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Action")) {
            return self.actionCall(path, method, args, call);
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Accessible")) {
            if (std.mem.eql(u8, method, "GetChildAtIndex")) {
                const child_index = variantInt32(args, 0);
                if (child_index < 0) return invalidCall(call, "child index must be non-negative");
                const child = self.childPath(path, @intCast(child_index)) orelse return invalidCall(call, "child index is out of range");
                return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("((so))", self.unique_name.ptr, child));
            }
            if (std.mem.eql(u8, method, "GetChildren")) return self.returnChildren(path, call);
            if (std.mem.eql(u8, method, "GetIndexInParent")) return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(i)", self.getIndexInParent(path)));
            if (std.mem.eql(u8, method, "GetRole")) return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(u)", self.roleFor(path)));
            if (std.mem.eql(u8, method, "GetRoleName") or std.mem.eql(u8, method, "GetLocalizedRoleName")) return returnString(call, std.mem.span(roleName(self.roleFor(path))));
            if (std.mem.eql(u8, method, "GetState")) return self.returnState(path, call);
            if (std.mem.eql(u8, method, "GetAttributes")) return c.g_dbus_method_invocation_return_value(call, emptyArray("a{ss}") catch return invalidCall(call, "allocation failed"));
            if (std.mem.eql(u8, method, "GetRelationSet")) return c.g_dbus_method_invocation_return_value(call, emptyArray("a(ua(so))") catch return invalidCall(call, "allocation failed"));
            if (std.mem.eql(u8, method, "GetApplication")) return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("((so))", self.unique_name.ptr, root_path));
            if (std.mem.eql(u8, method, "GetInterfaces")) return self.returnInterfaces(path, call);
            if (std.mem.eql(u8, method, "GetLocale")) return returnString(call, "C");
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Application")) {
            if (std.mem.eql(u8, method, "GetLocale")) return returnString(call, "C");
            if (std.mem.eql(u8, method, "GetApplicationBusAddress")) return returnString(call, self.bus_address);
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Component")) {
            if (std.mem.eql(u8, method, "GrabFocus")) {
                const index = self.findIndex(path) orelse return returnBool(call, false);
                const item = self.items[index];
                const accepted = item.state.focusable and item.state.enabled and item.state.sensitive and
                    self.enqueueRequestLocked(.{ .focus = item.id });
                return returnBool(call, accepted);
            }
            if (std.mem.eql(u8, method, "GetExtents")) {
                const rect = self.rectFor(path, variantUint32(args, 0));
                return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("((iiii))", rect.x, rect.y, rect.width, rect.height));
            }
            if (std.mem.eql(u8, method, "GetPosition")) {
                const rect = self.rectFor(path, variantUint32(args, 0));
                return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("((ii))", rect.x, rect.y));
            }
            if (std.mem.eql(u8, method, "GetSize")) {
                const rect = self.rectFor(path, 0);
                return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("((ii))", rect.width, rect.height));
            }
            if (std.mem.eql(u8, method, "GetLayer")) return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(u)", if (std.mem.eql(u8, std.mem.span(path), window_path)) @as(u32, c.ATSPI_LAYER_WINDOW) else c.ATSPI_LAYER_WIDGET));
            if (std.mem.eql(u8, method, "GetMDIZOrder")) return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(n)", @as(i16, 0)));
            if (std.mem.eql(u8, method, "GetAlpha")) return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(d)", @as(f64, 1)));
            if (std.mem.eql(u8, method, "GrabFocus")) return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(b)", @as(c.gboolean, 0)));
            if (std.mem.eql(u8, method, "Contains")) return self.returnContains(path, args, call);
            if (std.mem.eql(u8, method, "GetAccessibleAtPoint")) return self.returnAccessibleAtPoint(path, args, call);
        }
        invalidCall(call, "unsupported AT-SPI method");
    }

    fn textCall(self: *Bridge, path: [*c]const u8, method: []const u8, args: *c.GVariant, call: *c.GDBusMethodInvocation) void {
        const index = self.findIndex(path) orelse return invalidCall(call, "text object was not found");
        const item = self.items[index];
        const snapshot = item.text orelse return invalidCall(call, "object does not expose text");
        const count = scalarCount(snapshot.bytes) orelse return invalidCall(call, "text is not valid UTF-8");

        if (std.mem.eql(u8, method, "GetText")) {
            const start = variantInt32(args, 0);
            const requested_end = variantInt32(args, 1);
            const end = resolveTextEnd(requested_end, count) orelse return invalidCall(call, "text range is out of bounds");
            if (start < 0 or @as(usize, @intCast(start)) > end)
                return invalidCall(call, "text range is out of bounds");
            const first = byteOffset(snapshot.bytes, @intCast(start)) orelse return invalidCall(call, "invalid text start offset");
            const last = byteOffset(snapshot.bytes, end) orelse return invalidCall(call, "invalid text end offset");
            return returnString(call, snapshot.bytes[first..last]);
        }
        if (std.mem.eql(u8, method, "SetCaretOffset")) {
            const offset = variantInt32(args, 0);
            const accepted = offset >= 0 and @as(usize, @intCast(offset)) <= count and item.state.enabled and item.state.sensitive and
                self.enqueueRequestLocked(.{ .set_caret = .{ .id = item.id, .offset = @intCast(offset) } });
            return returnBool(call, accepted);
        }
        if (std.mem.eql(u8, method, "GetNSelections"))
            return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(i)", @as(i32, if (snapshot.selection != null) 1 else 0)));
        if (std.mem.eql(u8, method, "GetSelection")) {
            const selection_index = variantInt32(args, 0);
            const selection = snapshot.selection orelse return invalidCall(call, "selection index is out of range");
            if (selection_index != 0) return invalidCall(call, "selection index is out of range");
            return c.g_dbus_method_invocation_return_value(call, c.g_variant_new("(ii)", @as(i32, @intCast(selection.start)), @as(i32, @intCast(selection.end))));
        }
        if (std.mem.eql(u8, method, "SetSelection")) {
            const selection_index = variantInt32(args, 0);
            const start = variantInt32(args, 1);
            const end = variantInt32(args, 2);
            const accepted = selection_index == 0 and snapshot.selection != null and start >= 0 and end > start and
                @as(usize, @intCast(end)) <= count and item.state.enabled and item.state.sensitive and
                self.enqueueRequestLocked(.{ .set_selection = .{ .id = item.id, .start = @intCast(start), .end = @intCast(end) } });
            return returnBool(call, accepted);
        }
        if (std.mem.eql(u8, method, "AddSelection")) {
            const start = variantInt32(args, 0);
            const end = variantInt32(args, 1);
            const accepted = snapshot.selection == null and start >= 0 and end > start and
                @as(usize, @intCast(end)) <= count and item.state.enabled and item.state.sensitive and
                self.enqueueRequestLocked(.{ .add_selection = .{ .id = item.id, .start = @intCast(start), .end = @intCast(end) } });
            return returnBool(call, accepted);
        }
        if (std.mem.eql(u8, method, "RemoveSelection")) {
            const selection_index = variantInt32(args, 0);
            const accepted = selection_index == 0 and snapshot.selection != null and item.state.enabled and item.state.sensitive and
                self.enqueueRequestLocked(.{ .remove_selection = .{ .id = item.id, .index = 0 } });
            return returnBool(call, accepted);
        }
        invalidCall(call, "unsupported AT-SPI Text method");
    }

    fn editableTextCall(self: *Bridge, path: [*c]const u8, method: []const u8, args: *c.GVariant, call: *c.GDBusMethodInvocation) void {
        const index = self.findIndex(path) orelse return invalidCall(call, "editable text object was not found");
        const item = self.items[index];
        const snapshot = item.text orelse return invalidCall(call, "object does not expose editable text");
        if (!snapshot.editable) return invalidCall(call, "object is not editable");
        const count = scalarCount(snapshot.bytes) orelse return invalidCall(call, "text is not valid UTF-8");
        if (!item.state.enabled or !item.state.sensitive) return returnBool(call, false);

        if (std.mem.eql(u8, method, "SetTextContents")) {
            const text = variantString(args, 0);
            if (scalarCount(text) == null) return returnBool(call, false);
            return returnBool(call, self.enqueueRequestLocked(.{ .set_text = .{ .id = item.id, .text = text } }));
        }
        if (std.mem.eql(u8, method, "InsertText")) {
            const position = variantInt32(args, 0);
            const text = variantString(args, 1);
            const byte_length = variantInt32(args, 2);
            if (position < 0 or @as(usize, @intCast(position)) > count or byte_length < 0) return returnBool(call, false);
            // EditableText's InsertText length is specified in bytes, unlike position.
            const inserted_len = @min(text.len, @as(usize, @intCast(byte_length)));
            const inserted = text[0..inserted_len];
            if (scalarCount(inserted) == null) return returnBool(call, false);
            return returnBool(call, self.enqueueRequestLocked(.{ .insert_text = .{
                .id = item.id,
                .offset = @intCast(position),
                .text = inserted,
            } }));
        }
        if (std.mem.eql(u8, method, "DeleteText")) {
            const start = variantInt32(args, 0);
            const end = variantInt32(args, 1);
            if (start < 0 or end < start or @as(usize, @intCast(end)) > count) return returnBool(call, false);
            return returnBool(call, self.enqueueRequestLocked(.{ .delete_text = .{
                .id = item.id,
                .start = @intCast(start),
                .end = @intCast(end),
            } }));
        }
        invalidCall(call, "unsupported AT-SPI EditableText method");
    }

    fn actionCall(self: *Bridge, path: [*c]const u8, method: []const u8, args: *c.GVariant, call: *c.GDBusMethodInvocation) void {
        const index = self.findIndex(path) orelse return invalidCall(call, "action object was not found");
        const item = self.items[index];
        if (!item.action or !supportsAction(item.role)) return invalidCall(call, "object does not expose an action");
        if (std.mem.eql(u8, method, "GetName") or std.mem.eql(u8, method, "GetLocalizedName")) {
            if (variantInt32(args, 0) != 0) return invalidCall(call, "action index is out of range");
            return returnString(call, "click");
        }
        if (std.mem.eql(u8, method, "GetDescription")) {
            if (variantInt32(args, 0) != 0) return invalidCall(call, "action index is out of range");
            return returnString(call, item.description);
        }
        if (std.mem.eql(u8, method, "GetKeyBinding")) {
            if (variantInt32(args, 0) != 0) return invalidCall(call, "action index is out of range");
            return returnString(call, "");
        }
        if (std.mem.eql(u8, method, "DoAction")) {
            const accepted = variantInt32(args, 0) == 0 and item.state.enabled and item.state.sensitive and
                self.enqueueRequestLocked(.{ .activate = item.id });
            return returnBool(call, accepted);
        }
        invalidCall(call, "unsupported AT-SPI Action method");
    }

    fn enqueueRequestLocked(self: *Bridge, request: Request) bool {
        if (self.request_count == request_queue_capacity) return false;
        const owned = cloneRequest(self.allocator, request) catch return false;
        const index = (self.request_head + self.request_count) % request_queue_capacity;
        self.queued_requests[index] = owned;
        self.request_count += 1;
        return true;
    }

    fn returnChildren(self: *Bridge, path: [*c]const u8, invocation: *c.GDBusMethodInvocation) void {
        const builder = makeBuilder("a(so)") catch return invalidCall(invocation, "allocation failed");
        defer c.g_variant_builder_unref(builder);
        if (std.mem.eql(u8, std.mem.span(path), root_path)) {
            c.g_variant_builder_add_value(builder, c.g_variant_new("(so)", self.unique_name.ptr, window_path));
        } else if (std.mem.eql(u8, std.mem.span(path), window_path)) {
            for (self.items, 0..) |item, index| if (item.parent == null) {
                c.g_variant_builder_add_value(builder, c.g_variant_new("(so)", self.unique_name.ptr, self.paths[index].ptr));
            };
        } else if (self.findIndex(path)) |parent_index| {
            for (self.items, 0..) |item, index| if (item.parent) |parent_id| {
                if (std.mem.eql(u8, parent_id, self.items[parent_index].id)) c.g_variant_builder_add_value(builder, c.g_variant_new("(so)", self.unique_name.ptr, self.paths[index].ptr));
            };
        }
        c.g_dbus_method_invocation_return_value(invocation, c.g_variant_new("(@a(so))", c.g_variant_builder_end(builder)));
    }

    fn returnState(self: *Bridge, path: [*c]const u8, invocation: *c.GDBusMethodInvocation) void {
        const state = self.stateFor(path);
        const builder = makeBuilder("au") catch return invalidCall(invocation, "allocation failed");
        defer c.g_variant_builder_unref(builder);
        inline for (@typeInfo(State).@"struct".fields) |field| {
            if (@field(state, field.name)) c.g_variant_builder_add_value(builder, c.g_variant_new_uint32(stateValue(field.name)));
        }
        c.g_dbus_method_invocation_return_value(invocation, c.g_variant_new("(@au)", c.g_variant_builder_end(builder)));
    }

    fn returnInterfaces(self: *Bridge, path: [*c]const u8, invocation: *c.GDBusMethodInvocation) void {
        const builder = makeBuilder("as") catch return invalidCall(invocation, "allocation failed");
        defer c.g_variant_builder_unref(builder);
        c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.Accessible"));
        if (std.mem.eql(u8, std.mem.span(path), root_path)) {
            c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.Application"));
        } else if (std.mem.eql(u8, std.mem.span(path), window_path)) {
            c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.Component"));
        } else if (self.findIndex(path)) |index| {
            const item = self.items[index];
            c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.Component"));
            if (item.text) |text| {
                c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.Text"));
                if (text.editable) c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.EditableText"));
            }
            if (item.action) c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.Action"));
            if (item.value != null) c.g_variant_builder_add_value(builder, c.g_variant_new_string("org.a11y.atspi.Value"));
        }
        c.g_dbus_method_invocation_return_value(invocation, c.g_variant_new("(@as)", c.g_variant_builder_end(builder)));
    }

    fn returnContains(self: *Bridge, path: [*c]const u8, args: *c.GVariant, invocation: *c.GDBusMethodInvocation) void {
        const x = variantInt32(args, 0);
        const y = variantInt32(args, 1);
        const rect = self.rectFor(path, variantUint32(args, 2));
        const inside = x >= rect.x and y >= rect.y and x < rect.x + rect.width and y < rect.y + rect.height;
        c.g_dbus_method_invocation_return_value(invocation, c.g_variant_new("(b)", inside));
    }

    fn returnAccessibleAtPoint(self: *Bridge, path: [*c]const u8, args: *c.GVariant, invocation: *c.GDBusMethodInvocation) void {
        const x = variantInt32(args, 0);
        const y = variantInt32(args, 1);
        const coord = variantUint32(args, 2);
        var answer: [*:0]const u8 = null_path;
        var i = self.items.len;
        while (i > 0) {
            i -= 1;
            if (!isDescendant(self, i, path)) continue;
            const rect = self.rectFor(self.paths[i].ptr, coord);
            if (x >= rect.x and y >= rect.y and x < rect.x + rect.width and y < rect.y + rect.height) {
                answer = self.paths[i].ptr;
                break;
            }
        }
        if (std.mem.eql(u8, std.mem.span(answer), null_path)) {
            const rect = self.rectFor(window_path, coord);
            if (x >= rect.x and y >= rect.y and x < rect.x + rect.width and y < rect.y + rect.height) answer = window_path;
        }
        c.g_dbus_method_invocation_return_value(invocation, c.g_variant_new("((so))", self.unique_name.ptr, answer));
    }

    fn getProperty(
        connection: ?*c.GDBusConnection,
        sender: [*c]const u8,
        object_path: [*c]const u8,
        interface_name: [*c]const u8,
        property_name: [*c]const u8,
        error_out: [*c]?*c.GError,
        user_data: ?*anyopaque,
    ) callconv(.c) ?*c.GVariant {
        _ = connection;
        _ = sender;
        const self: *Bridge = @ptrCast(@alignCast(user_data.?));
        c.g_mutex_lock(&self.mutex);
        defer c.g_mutex_unlock(&self.mutex);
        const path = object_path;
        const iface = std.mem.span(interface_name);
        const property = std.mem.span(property_name);
        if (std.mem.eql(u8, iface, "org.a11y.atspi.Accessible")) {
            if (std.mem.eql(u8, property, "version")) return c.g_variant_new_uint32(1);
            if (std.mem.eql(u8, property, "Name")) return newString(self.nameFor(path));
            if (std.mem.eql(u8, property, "Description")) return newString(self.descriptionFor(path));
            if (std.mem.eql(u8, property, "Parent")) {
                const parent = self.parentPath(path);
                return c.g_variant_new("(so)", if (std.mem.eql(u8, std.mem.span(parent), null_path)) @as([*:0]const u8, "") else self.unique_name.ptr, parent);
            }
            if (std.mem.eql(u8, property, "ChildCount")) return c.g_variant_new_int32(self.childCount(path));
            if (std.mem.eql(u8, property, "Locale")) return newString("C");
            if (std.mem.eql(u8, property, "AccessibleId")) return newString(self.idFor(path));
            if (std.mem.eql(u8, property, "HelpText")) return newString("");
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Text")) {
            const index = self.findIndex(path) orelse {
                setGError(error_out, "text object was not found");
                return null;
            };
            const snapshot = self.items[index].text orelse {
                setGError(error_out, "object does not expose text");
                return null;
            };
            if (std.mem.eql(u8, property, "CharacterCount")) {
                const count = scalarCount(snapshot.bytes) orelse 0;
                return c.g_variant_new_int32(@intCast(count));
            }
            if (std.mem.eql(u8, property, "CaretOffset")) return c.g_variant_new_int32(@intCast(snapshot.caret));
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Value")) {
            const item = if (self.findIndex(path)) |index| self.items[index] else null;
            if (item) |entry| if (entry.value) |snapshot| {
                if (std.mem.eql(u8, property, "version")) return c.g_variant_new_uint32(1);
                if (std.mem.eql(u8, property, "MinimumValue")) return c.g_variant_new_double(snapshot.minimum);
                if (std.mem.eql(u8, property, "MaximumValue")) return c.g_variant_new_double(snapshot.maximum);
                if (std.mem.eql(u8, property, "MinimumIncrement")) return c.g_variant_new_double(snapshot.step);
                if (std.mem.eql(u8, property, "CurrentValue")) return c.g_variant_new_double(snapshot.current);
                if (std.mem.eql(u8, property, "Text")) return newString("");
            };
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Action")) {
            if (std.mem.eql(u8, property, "NActions")) {
                const has_action = if (self.findIndex(path)) |index| self.items[index].action else false;
                return c.g_variant_new_int32(if (has_action) 1 else 0);
            }
        } else if (std.mem.eql(u8, iface, "org.a11y.atspi.Application")) {
            if (std.mem.eql(u8, property, "ToolkitName")) return newString("justui");
            if (std.mem.eql(u8, property, "ToolkitVersion") or std.mem.eql(u8, property, "Version")) return newString("0");
            if (std.mem.eql(u8, property, "AtspiVersion")) return newString("2.1");
            if (std.mem.eql(u8, property, "InterfaceVersion")) return c.g_variant_new_uint32(1);
            if (std.mem.eql(u8, property, "Id")) return c.g_variant_new_int32(self.app_id);
        }
        setGError(error_out, "unsupported AT-SPI property");
        return null;
    }

    fn setProperty(
        connection: ?*c.GDBusConnection,
        sender: [*c]const u8,
        object_path: [*c]const u8,
        interface_name: [*c]const u8,
        property_name: [*c]const u8,
        value: ?*c.GVariant,
        error_out: [*c]?*c.GError,
        user_data: ?*anyopaque,
    ) callconv(.c) c.gboolean {
        _ = connection;
        _ = sender;
        const self: *Bridge = @ptrCast(@alignCast(user_data.?));
        c.g_mutex_lock(&self.mutex);
        defer c.g_mutex_unlock(&self.mutex);
        const iface = std.mem.span(interface_name);
        const property = std.mem.span(property_name);
        if (std.mem.eql(u8, iface, "org.a11y.atspi.Application") and std.mem.eql(u8, property, "Id")) {
            self.app_id = c.g_variant_get_int32(value);
            return 1;
        }
        if (std.mem.eql(u8, iface, "org.a11y.atspi.Value") and std.mem.eql(u8, property, "CurrentValue")) {
            if (self.findIndex(object_path)) |index| {
                const item = self.items[index];
                if (item.value) |snapshot| {
                    const next = c.g_variant_get_double(value);
                    if (next >= snapshot.minimum and next <= snapshot.maximum and item.state.enabled and item.state.sensitive and
                        self.enqueueRequestLocked(.{ .set_value = .{ .id = item.id, .value = next } })) return 1;
                }
            }
            setGError(error_out, "slider value is unavailable or outside its range");
            return 0;
        }
        setGError(error_out, "property is read-only");
        return 0;
    }
};

var vtable: c.GDBusInterfaceVTable = .{
    .method_call = Bridge.methodCall,
    .get_property = Bridge.getProperty,
    .set_property = Bridge.setProperty,
    .padding = [_]c.gpointer{null} ** 8,
};

fn stopLoop(data: ?*anyopaque) callconv(.c) c.gboolean {
    c.g_main_loop_quit(@ptrCast(@alignCast(data)));
    return 0;
}

fn runLoop(data: ?*anyopaque) callconv(.c) ?*anyopaque {
    const self: *Bridge = @ptrCast(@alignCast(data.?));
    c.g_main_loop_run(self.loop);
    return null;
}

fn cloneItems(allocator: std.mem.Allocator, source: []const Item) ![]const Item {
    const result = try allocator.alloc(Item, source.len);
    for (source, 0..) |item, i| {
        result[i] = item;
        result[i].id = try allocator.dupe(u8, item.id);
        result[i].name = try allocator.dupe(u8, item.name);
        result[i].description = try allocator.dupe(u8, item.description);
        if (item.parent) |parent| result[i].parent = try allocator.dupe(u8, parent);
        if (item.text) |text| result[i].text.?.bytes = try allocator.dupe(u8, text.bytes);
    }
    return result;
}

fn cloneRequest(allocator: std.mem.Allocator, source: Request) !Request {
    return switch (source) {
        .activate => |id| .{ .activate = try allocator.dupe(u8, id) },
        .focus => |id| .{ .focus = try allocator.dupe(u8, id) },
        .set_value => |request| .{ .set_value = .{ .id = try allocator.dupe(u8, request.id), .value = request.value } },
        .set_text => |request| blk: {
            const id = try allocator.dupe(u8, request.id);
            errdefer allocator.free(id);
            const text = try allocator.dupe(u8, request.text);
            break :blk .{ .set_text = .{ .id = id, .text = text } };
        },
        .insert_text => |request| blk: {
            const id = try allocator.dupe(u8, request.id);
            errdefer allocator.free(id);
            const text = try allocator.dupe(u8, request.text);
            break :blk .{ .insert_text = .{ .id = id, .offset = request.offset, .text = text } };
        },
        .delete_text => |request| .{ .delete_text = .{
            .id = try allocator.dupe(u8, request.id),
            .start = request.start,
            .end = request.end,
        } },
        .set_caret => |request| .{ .set_caret = .{
            .id = try allocator.dupe(u8, request.id),
            .offset = request.offset,
        } },
        .set_selection => |request| .{ .set_selection = .{
            .id = try allocator.dupe(u8, request.id),
            .start = request.start,
            .end = request.end,
        } },
        .add_selection => |request| .{ .add_selection = .{
            .id = try allocator.dupe(u8, request.id),
            .start = request.start,
            .end = request.end,
        } },
        .remove_selection => |request| .{ .remove_selection = .{
            .id = try allocator.dupe(u8, request.id),
            .index = request.index,
        } },
    };
}

fn scalarCount(bytes: []const u8) ?usize {
    if (!std.unicode.utf8ValidateSlice(bytes)) return null;
    var offset: usize = 0;
    var count: usize = 0;
    while (offset < bytes.len) {
        offset += std.unicode.utf8ByteSequenceLength(bytes[offset]) catch return null;
        count += 1;
    }
    return count;
}

fn byteOffset(bytes: []const u8, scalar_offset: usize) ?usize {
    if (!std.unicode.utf8ValidateSlice(bytes)) return null;
    var offset: usize = 0;
    var count: usize = 0;
    while (count < scalar_offset and offset < bytes.len) : (count += 1) {
        offset += std.unicode.utf8ByteSequenceLength(bytes[offset]) catch return null;
    }
    return if (count == scalar_offset) offset else null;
}

fn validTextSnapshot(text: TextSnapshot) bool {
    const count = scalarCount(text.bytes) orelse return false;
    if (count > std.math.maxInt(i32) or text.caret > count) return false;
    if (text.selection) |selection| {
        if (selection.start >= selection.end or selection.end > count) return false;
    }
    return true;
}

fn validValue(value: Value) bool {
    return std.math.isFinite(value.minimum) and std.math.isFinite(value.maximum) and
        value.current >= value.minimum and value.current <= value.maximum and
        std.math.isFinite(value.step) and value.step >= 0;
}

fn supportsAction(role: Role) bool {
    return role == .button or role == .check_box;
}

fn resolveTextEnd(end: i32, count: usize) ?usize {
    if (end == -1) return count;
    if (end < 0) return null;
    const value: usize = @intCast(end);
    return if (value <= count) value else null;
}

const TextDifference = struct {
    offset: usize,
    removed: []const u8,
    inserted: []const u8,
};

fn textDifference(old: []const u8, new: []const u8) ?TextDifference {
    if (std.mem.eql(u8, old, new)) return null;
    var old_start: usize = 0;
    var new_start: usize = 0;
    var prefix_count: usize = 0;
    while (old_start < old.len and new_start < new.len) {
        const old_len: usize = std.unicode.utf8ByteSequenceLength(old[old_start]) catch unreachable;
        const new_len: usize = std.unicode.utf8ByteSequenceLength(new[new_start]) catch unreachable;
        if (old_len != new_len or !std.mem.eql(u8, old[old_start .. old_start + old_len], new[new_start .. new_start + new_len])) break;
        old_start += old_len;
        new_start += new_len;
        prefix_count += 1;
    }

    var old_end = old.len;
    var new_end = new.len;
    while (old_end > old_start and new_end > new_start) {
        const old_previous = previousScalarStart(old, old_end);
        const new_previous = previousScalarStart(new, new_end);
        const old_scalar = old[old_previous..old_end];
        const new_scalar = new[new_previous..new_end];
        if (!std.mem.eql(u8, old_scalar, new_scalar)) break;
        old_end = old_previous;
        new_end = new_previous;
    }
    return .{
        .offset = prefix_count,
        .removed = old[old_start..old_end],
        .inserted = new[new_start..new_end],
    };
}

fn previousScalarStart(bytes: []const u8, end: usize) usize {
    var start = end - 1;
    while (start > 0 and (bytes[start] & 0xc0) == 0x80) start -= 1;
    return start;
}

fn validId(id: []const u8) bool {
    if (id.len == 0 or id.len > 96) return false;
    for (id) |byte| if (!std.ascii.isAlphanumeric(byte) and byte != '_') return false;
    return true;
}

fn sameParent(a: ?[]const u8, b: ?[]const u8) bool {
    if (a == null or b == null) return a == null and b == null;
    return std.mem.eql(u8, a.?, b.?);
}

fn roleValue(role: Role) c.guint {
    return switch (role) {
        .alert => c.ATSPI_ROLE_ALERT,
        .button => c.ATSPI_ROLE_PUSH_BUTTON,
        .check_box => c.ATSPI_ROLE_CHECK_BOX,
        .dialog => c.ATSPI_ROLE_DIALOG,
        .heading => c.ATSPI_ROLE_HEADING,
        .image => c.ATSPI_ROLE_IMAGE,
        .label => c.ATSPI_ROLE_LABEL,
        .link => c.ATSPI_ROLE_LINK,
        .list => c.ATSPI_ROLE_LIST,
        .list_item => c.ATSPI_ROLE_LIST_ITEM,
        .menu => c.ATSPI_ROLE_MENU,
        .menu_item => c.ATSPI_ROLE_MENU_ITEM,
        .page_tab => c.ATSPI_ROLE_PAGE_TAB,
        .progress_bar => c.ATSPI_ROLE_PROGRESS_BAR,
        .radio_button => c.ATSPI_ROLE_RADIO_BUTTON,
        .slider => c.ATSPI_ROLE_SLIDER,
        .text => c.ATSPI_ROLE_TEXT,
        .table => c.ATSPI_ROLE_TABLE,
        .table_cell => c.ATSPI_ROLE_TABLE_CELL,
        .table_row => c.ATSPI_ROLE_TABLE_ROW,
    };
}

fn roleName(role: c.guint) [*:0]const u8 {
    return switch (role) {
        c.ATSPI_ROLE_APPLICATION => "application",
        c.ATSPI_ROLE_WINDOW => "window",
        c.ATSPI_ROLE_ALERT => "alert",
        c.ATSPI_ROLE_PUSH_BUTTON => "push button",
        c.ATSPI_ROLE_CHECK_BOX => "check box",
        c.ATSPI_ROLE_DIALOG => "dialog",
        c.ATSPI_ROLE_HEADING => "heading",
        c.ATSPI_ROLE_IMAGE => "image",
        c.ATSPI_ROLE_LABEL => "label",
        c.ATSPI_ROLE_LINK => "link",
        c.ATSPI_ROLE_LIST => "list",
        c.ATSPI_ROLE_LIST_ITEM => "list item",
        c.ATSPI_ROLE_MENU => "menu",
        c.ATSPI_ROLE_MENU_ITEM => "menu item",
        c.ATSPI_ROLE_PAGE_TAB => "page tab",
        c.ATSPI_ROLE_PROGRESS_BAR => "progress bar",
        c.ATSPI_ROLE_RADIO_BUTTON => "radio button",
        c.ATSPI_ROLE_SLIDER => "slider",
        c.ATSPI_ROLE_TEXT => "text",
        c.ATSPI_ROLE_TABLE => "table",
        c.ATSPI_ROLE_TABLE_CELL => "table cell",
        c.ATSPI_ROLE_TABLE_ROW => "table row",
        else => "unknown",
    };
}

fn stateValue(name: []const u8) u32 {
    if (std.mem.eql(u8, name, "enabled")) return c.ATSPI_STATE_ENABLED;
    if (std.mem.eql(u8, name, "sensitive")) return c.ATSPI_STATE_SENSITIVE;
    if (std.mem.eql(u8, name, "visible")) return c.ATSPI_STATE_VISIBLE;
    if (std.mem.eql(u8, name, "showing")) return c.ATSPI_STATE_SHOWING;
    if (std.mem.eql(u8, name, "focusable")) return c.ATSPI_STATE_FOCUSABLE;
    if (std.mem.eql(u8, name, "focused")) return c.ATSPI_STATE_FOCUSED;
    if (std.mem.eql(u8, name, "selected")) return c.ATSPI_STATE_SELECTED;
    if (std.mem.eql(u8, name, "checked")) return c.ATSPI_STATE_CHECKED;
    return 0;
}

fn makeBuilder(signature: [*:0]const u8) !*c.GVariantBuilder {
    const ty = c.g_variant_type_new(signature) orelse return error.OutOfMemory;
    defer c.g_variant_type_free(ty);
    return c.g_variant_builder_new(ty) orelse error.OutOfMemory;
}

fn emptyArray(signature: [*:0]const u8) !*c.GVariant {
    const builder = try makeBuilder(signature);
    defer c.g_variant_builder_unref(builder);
    return c.g_variant_builder_end(builder) orelse error.OutOfMemory;
}

fn variantInt32(tuple: *c.GVariant, index: usize) i32 {
    const child = c.g_variant_get_child_value(tuple, index);
    defer c.g_variant_unref(child);
    return c.g_variant_get_int32(child);
}

fn variantUint32(tuple: *c.GVariant, index: usize) u32 {
    const child = c.g_variant_get_child_value(tuple, index);
    defer c.g_variant_unref(child);
    return c.g_variant_get_uint32(child);
}

fn variantString(tuple: *c.GVariant, index: usize) []const u8 {
    const child = c.g_variant_get_child_value(tuple, index);
    defer c.g_variant_unref(child);
    return std.mem.span(c.g_variant_get_string(child, null));
}

fn returnBool(invocation: *c.GDBusMethodInvocation, accepted: bool) void {
    c.g_dbus_method_invocation_return_value(invocation, c.g_variant_new("(b)", @as(c.gboolean, @intFromBool(accepted))));
}

fn eventParameters(detail: [*:0]const u8, detail1: i32, detail2: i32, data: *c.GVariant) !*c.GVariant {
    const properties = try emptyArray("a{sv}");
    return c.g_variant_new("(sii@v@a{sv})", detail, detail1, detail2, c.g_variant_new_variant(data), properties) orelse error.OutOfMemory;
}

fn returnString(invocation: *c.GDBusMethodInvocation, value: []const u8) void {
    const owned = std.heap.page_allocator.dupeZ(u8, value) catch return invalidCall(invocation, "allocation failed");
    defer std.heap.page_allocator.free(owned);
    c.g_dbus_method_invocation_return_value(invocation, c.g_variant_new("(s)", owned.ptr));
}

fn newString(value: []const u8) *c.GVariant {
    const owned = std.heap.page_allocator.dupeZ(u8, value) catch unreachable;
    defer std.heap.page_allocator.free(owned);
    return c.g_variant_new_string(owned.ptr) orelse unreachable;
}

fn isDescendant(self: *const Bridge, index: usize, path: [*c]const u8) bool {
    if (std.mem.eql(u8, std.mem.span(path), window_path)) return true;
    var current: ?usize = index;
    while (current) |i| {
        const parent_id = self.items[i].parent orelse return false;
        if (std.mem.eql(u8, std.mem.span(path), std.mem.span(self.pathForId(parent_id) orelse return false))) return true;
        current = null;
        for (self.items, 0..) |item, parent_index| if (std.mem.eql(u8, item.id, parent_id)) {
            current = parent_index;
            break;
        };
    }
    return false;
}

fn invalidCall(invocation: *c.GDBusMethodInvocation, message: [*:0]const u8) void {
    c.g_dbus_method_invocation_return_dbus_error(invocation, "org.a11y.atspi.Error.InvalidArgument", message);
}

fn setGError(error_out: [*c]?*c.GError, message: [*:0]const u8) void {
    c.g_set_error_literal(error_out, c.g_quark_from_static_string("justui-atspi-error"), 1, message);
}

fn clearGError(err: *?*c.GError) void {
    if (err.*) |value| {
        c.g_error_free(value);
        err.* = null;
    }
}

fn failGError(err: *?*c.GError) error{AccessibilityUnavailable} {
    if (err.*) |value| std.debug.print("AT-SPI D-Bus error: {s}\n", .{std.mem.span(value.message)});
    clearGError(err);
    return error.AccessibilityUnavailable;
}

test "semantic identifiers are valid D-Bus path components" {
    try std.testing.expect(validId("main_label_2"));
    try std.testing.expect(!validId("two words"));
    try std.testing.expect(!validId(""));
}

test "AT-SPI roles map to standard wire values" {
    try std.testing.expectEqual(@as(u32, c.ATSPI_ROLE_PUSH_BUTTON), roleValue(.button));
    try std.testing.expectEqualStrings("heading", std.mem.span(roleName(roleValue(.heading))));
    try std.testing.expect(supportsAction(.button));
    try std.testing.expect(supportsAction(.check_box));
    try std.testing.expect(!supportsAction(.text));
}

test "AT-SPI Text and EditableText introspection matches the protocol surface" {
    var err: ?*c.GError = null;
    const node = c.g_dbus_node_info_new_for_xml(introspection_xml, &err) orelse return error.InvalidIntrospection;
    defer c.g_dbus_node_info_unref(node);
    const text = c.g_dbus_node_info_lookup_interface(node, "org.a11y.atspi.Text") orelse return error.InvalidIntrospection;
    const editable = c.g_dbus_node_info_lookup_interface(node, "org.a11y.atspi.EditableText") orelse return error.InvalidIntrospection;
    const action = c.g_dbus_node_info_lookup_interface(node, "org.a11y.atspi.Action") orelse return error.InvalidIntrospection;

    try expectMethodSignature(text, "GetText", "ii", "s");
    try expectMethodSignature(text, "SetCaretOffset", "i", "b");
    try expectMethodSignature(text, "GetNSelections", "", "i");
    try expectMethodSignature(text, "GetSelection", "i", "ii");
    try expectMethodSignature(text, "SetSelection", "iii", "b");
    try expectMethodSignature(text, "AddSelection", "ii", "b");
    try expectMethodSignature(text, "RemoveSelection", "i", "b");
    try expectMethodSignature(editable, "SetTextContents", "s", "b");
    try expectMethodSignature(editable, "InsertText", "isi", "b");
    try expectMethodSignature(editable, "DeleteText", "ii", "b");
    try expectMethodSignature(action, "DoAction", "i", "b");
    try expectPropertySignature(text, "CharacterCount", "i");
    try expectPropertySignature(text, "CaretOffset", "i");
    try expectPropertySignature(action, "NActions", "i");
}

test "AT-SPI text and state event payloads use the standard event signature" {
    const params = try eventParameters("insert", 2, 1, newString("é"));
    defer c.g_variant_unref(params);
    try std.testing.expectEqualStrings("(siiva{sv})", std.mem.span(c.g_variant_get_type_string(params)));
}

test "AT-SPI text offsets count Unicode scalar values" {
    const text = "Aé🦊Z";
    try std.testing.expectEqual(@as(?usize, 4), scalarCount(text));
    try std.testing.expectEqual(@as(?usize, 0), byteOffset(text, 0));
    try std.testing.expectEqual(@as(?usize, 1), byteOffset(text, 1));
    try std.testing.expectEqual(@as(?usize, 3), byteOffset(text, 2));
    try std.testing.expectEqual(@as(?usize, 7), byteOffset(text, 3));
    try std.testing.expectEqual(@as(?usize, 8), byteOffset(text, 4));
    try std.testing.expectEqual(@as(?usize, null), byteOffset(text, 5));
    const first = byteOffset(text, 1).?;
    const last = byteOffset(text, 3).?;
    try std.testing.expectEqualStrings("é🦊", text[first..last]);
    try std.testing.expectEqual(@as(?usize, 4), resolveTextEnd(-1, 4));
    try std.testing.expectEqual(@as(?usize, 3), resolveTextEnd(3, 4));
    try std.testing.expectEqual(@as(?usize, null), resolveTextEnd(-2, 4));
    try std.testing.expectEqual(@as(?usize, null), resolveTextEnd(5, 4));
}

test "AT-SPI text change events compute scalar insertion and deletion ranges" {
    const replacement = textDifference("Aé🦊Z", "Aé🐈Z").?;
    try std.testing.expectEqual(@as(usize, 2), replacement.offset);
    try std.testing.expectEqualStrings("🦊", replacement.removed);
    try std.testing.expectEqualStrings("🐈", replacement.inserted);

    const insertion = textDifference("AéZ", "Aé🦊Z").?;
    try std.testing.expectEqual(@as(usize, 2), insertion.offset);
    try std.testing.expectEqualStrings("", insertion.removed);
    try std.testing.expectEqualStrings("🦊", insertion.inserted);

    const deletion = textDifference("Aé🦊Z", "AéZ").?;
    try std.testing.expectEqual(@as(usize, 2), deletion.offset);
    try std.testing.expectEqualStrings("🦊", deletion.removed);
    try std.testing.expectEqualStrings("", deletion.inserted);
}

test "AT-SPI stable item snapshots can refresh without replacing registered paths" {
    const original = [_]Item{.{
        .id = "chat_input",
        .role = .text,
        .name = "before",
        .text = .{ .bytes = "before", .editable = true },
    }};
    const updated = [_]Item{.{
        .id = "chat_input",
        .role = .text,
        .name = "after",
        .state = .{ .focused = true },
        .text = .{ .bytes = "after", .caret = 5, .editable = true },
    }};
    var bridge = Bridge{
        .allocator = std.testing.allocator,
        .items_arena = std.heap.ArenaAllocator.init(std.testing.allocator),
        .items = &original,
    };
    defer bridge.items_arena.deinit();

    try std.testing.expect(bridge.canRefreshInPlace(&updated));
    var different_id = updated;
    different_id[0].id = "other";
    try std.testing.expect(!bridge.canRefreshInPlace(&different_id));
    var different_interfaces = updated;
    different_interfaces[0].text.?.editable = false;
    try std.testing.expect(!bridge.canRefreshInPlace(&different_interfaces));
}

test "AT-SPI text snapshots reject invalid UTF-8 and out-of-range offsets" {
    try std.testing.expect(validTextSnapshot(.{ .bytes = "edit é", .caret = 6, .selection = .{ .start = 1, .end = 5 } }));
    try std.testing.expect(!validTextSnapshot(.{ .bytes = "edit", .caret = 5 }));
    try std.testing.expect(!validTextSnapshot(.{ .bytes = "edit", .selection = .{ .start = 2, .end = 2 } }));
    try std.testing.expect(!validTextSnapshot(.{ .bytes = &.{ 0xc3, 0x28 } }));
}

test "AT-SPI request copies own their identifiers and text" {
    var id: [4]u8 = .{ 'n', 'o', 'd', 'e' };
    var text: [3]u8 = .{ 'c', 'a', 't' };
    var request = try cloneRequest(std.testing.allocator, .{ .set_text = .{ .id = &id, .text = &text } });
    defer request.deinit(std.testing.allocator);
    id[0] = 'x';
    text[0] = 'b';
    try std.testing.expectEqualStrings("node", request.set_text.id);
    try std.testing.expectEqualStrings("cat", request.set_text.text);
}

test "AT-SPI request queue is bounded and transfers owned requests" {
    var bridge = Bridge{
        .allocator = std.testing.allocator,
        .items_arena = std.heap.ArenaAllocator.init(std.testing.allocator),
    };
    defer bridge.items_arena.deinit();
    c.g_mutex_init(&bridge.mutex);
    defer c.g_mutex_clear(&bridge.mutex);
    defer {
        while (bridge.takeRequest()) |request_value| {
            var request = request_value;
            request.deinit(std.testing.allocator);
        }
    }

    var id: [4]u8 = .{ 'b', 'o', 'x', '1' };
    for (0..request_queue_capacity) |_| try std.testing.expect(bridge.enqueueRequestLocked(.{ .activate = &id }));
    try std.testing.expect(!bridge.enqueueRequestLocked(.{ .activate = &id }));
    id[0] = 'x';

    var first = bridge.takeRequest().?;
    defer first.deinit(std.testing.allocator);
    try std.testing.expectEqualStrings("box1", first.activate);
    try std.testing.expectEqual(request_queue_capacity - 1, bridge.request_count);
    try std.testing.expect(bridge.enqueueRequestLocked(.{ .activate = "tail" }));
    try std.testing.expectEqual(@as(usize, request_queue_capacity), bridge.request_count);
    for (0..request_queue_capacity - 1) |_| {
        var request = bridge.takeRequest().?;
        request.deinit(std.testing.allocator);
    }
    var last = bridge.takeRequest().?;
    defer last.deinit(std.testing.allocator);
    try std.testing.expectEqualStrings("tail", last.activate);
    try std.testing.expect(bridge.takeRequest() == null);
}

fn expectMethodSignature(iface: *c.GDBusInterfaceInfo, name: [*:0]const u8, input: []const u8, output: []const u8) !void {
    const method = c.g_dbus_interface_info_lookup_method(iface, name) orelse return error.MissingIntrospectionMethod;
    const actual_input = try argumentSignature(std.testing.allocator, method[0].in_args);
    defer std.testing.allocator.free(actual_input);
    const actual_output = try argumentSignature(std.testing.allocator, method[0].out_args);
    defer std.testing.allocator.free(actual_output);
    try std.testing.expectEqualStrings(input, actual_input);
    try std.testing.expectEqualStrings(output, actual_output);
}

fn expectPropertySignature(iface: *c.GDBusInterfaceInfo, name: [*:0]const u8, signature: []const u8) !void {
    const property = c.g_dbus_interface_info_lookup_property(iface, name) orelse return error.MissingIntrospectionProperty;
    try std.testing.expectEqualStrings(signature, std.mem.span(property[0].signature));
}

fn argumentSignature(allocator: std.mem.Allocator, arguments: [*c]?*c.GDBusArgInfo) ![]u8 {
    var signature: std.ArrayList(u8) = .empty;
    errdefer signature.deinit(allocator);
    var index: usize = 0;
    while (arguments[index]) |argument| : (index += 1) try signature.appendSlice(allocator, std.mem.span(argument.signature));
    return signature.toOwnedSlice(allocator);
}
