const std = @import("std");

pub const max_payload_bytes: usize = 16 * 1024 * 1024;
const max_type_count = 256;

pub fn Drop(comptime c: type) type {
    return struct {
        const Self = @This();

        pub const Failure = enum {
            unsupported_type,
            request_failed,
            payload_too_large,
            invalid_payload,
            out_of_memory,
        };

        pub const Result = union(enum) {
            none,
            consumed,
            files: []const []const u8,
            failed: Failure,
        };

        const Atoms = struct {
            aware: c.Atom,
            enter: c.Atom,
            position: c.Atom,
            status: c.Atom,
            leave: c.Atom,
            drop: c.Atom,
            finished: c.Atom,
            selection: c.Atom,
            type_list: c.Atom,
            uri_list: c.Atom,
            atom: c.Atom,
            property: c.Atom,
            copy: c.Atom,
        };

        display: *c.Display,
        window: c.Window,
        atoms: Atoms,
        source: c.Window = 0,
        version: u8 = 0,
        target: c.Atom = 0,
        request_pending: bool = false,
        files_data: ?[]const []const u8 = null,

        /// Registers this window as an XDND v5 receiver.
        pub fn init(display: *c.Display, window: c.Window) !Self {
            const self = Self{
                .display = display,
                .window = window,
                .atoms = .{
                    .aware = intern(display, "XdndAware"),
                    .enter = intern(display, "XdndEnter"),
                    .position = intern(display, "XdndPosition"),
                    .status = intern(display, "XdndStatus"),
                    .leave = intern(display, "XdndLeave"),
                    .drop = intern(display, "XdndDrop"),
                    .finished = intern(display, "XdndFinished"),
                    .selection = intern(display, "XdndSelection"),
                    .type_list = intern(display, "XdndTypeList"),
                    .uri_list = intern(display, "text/uri-list"),
                    .atom = intern(display, "ATOM"),
                    .property = intern(display, "JUSTUI_XDND_DATA"),
                    .copy = intern(display, "XdndActionCopy"),
                },
            };
            var aware_version: c_ulong = 5;
            _ = c.XChangeProperty(
                display,
                window,
                self.atoms.aware,
                self.atoms.atom,
                32,
                c.PropModeReplace,
                @ptrCast(&aware_version),
                1,
            );
            _ = c.XFlush(display);
            return self;
        }

        /// Returned file paths are borrowed until the next successful drop or deinit.
        pub fn handle(self: *Self, event: *const c.XEvent) Result {
            if (event.type == c.ClientMessage) {
                const message = event.xclient;
                if (message.message_type == self.atoms.enter) return self.handleEnter(message);
                if (message.message_type == self.atoms.position) return self.handlePosition(message);
                if (message.message_type == self.atoms.leave) return self.handleLeave(message);
                if (message.message_type == self.atoms.drop) return self.handleDrop(message);
                return .none;
            }
            if (event.type == c.SelectionNotify) return self.handleSelectionNotify(event.xselection);
            return .none;
        }

        pub fn deinit(self: *Self) void {
            _ = c.XDeleteProperty(self.display, self.window, self.atoms.aware);
            _ = c.XDeleteProperty(self.display, self.window, self.atoms.property);
            _ = c.XFlush(self.display);
            self.freeFiles();
            self.clearDrag();
        }

        fn handleEnter(self: *Self, message: c.XClientMessageEvent) Result {
            self.clearDrag();
            self.source = @intCast(readData32(message.data.l[0]));
            const flags = readData32(message.data.l[1]);
            const offered_version: u8 = @truncate(flags >> 24);
            self.version = @min(offered_version, 5);
            if (self.source == 0 or self.version < 3) return .consumed;

            const has_type_list = (flags & 1) != 0;
            if (has_type_list) {
                self.target = self.findUriListInProperty(self.source) orelse 0;
            } else {
                for (message.data.l[2..5]) |value| {
                    if (value != 0 and @as(c.Atom, @intCast(readData32(value))) == self.atoms.uri_list) {
                        self.target = self.atoms.uri_list;
                        break;
                    }
                }
            }
            return .consumed;
        }

        fn handlePosition(self: *Self, message: c.XClientMessageEvent) Result {
            const source: c.Window = @intCast(readData32(message.data.l[0]));
            if (source == 0 or source != self.source) return .none;
            const action: c.Atom = @intCast(readData32(message.data.l[4]));
            const accepted = self.version >= 3 and self.target == self.atoms.uri_list and action == self.atoms.copy;
            self.sendClient(source, self.atoms.status, .{
                @truncate(self.window),
                if (accepted) 1 else 0,
                0,
                0,
                if (accepted) @as(u32, @truncate(self.atoms.copy)) else 0,
            });
            return .consumed;
        }

        fn handleLeave(self: *Self, message: c.XClientMessageEvent) Result {
            const source: c.Window = @intCast(readData32(message.data.l[0]));
            if (source != self.source) return .none;
            self.clearDrag();
            return .consumed;
        }

        fn handleDrop(self: *Self, message: c.XClientMessageEvent) Result {
            const source: c.Window = @intCast(readData32(message.data.l[0]));
            if (source == 0 or source != self.source) return .none;
            if (self.version < 3 or self.target != self.atoms.uri_list) {
                self.finish(false);
                return .{ .failed = .unsupported_type };
            }
            self.request_pending = true;
            _ = c.XConvertSelection(
                self.display,
                self.atoms.selection,
                self.target,
                self.atoms.property,
                self.window,
                @as(c_ulong, readData32(message.data.l[2])),
            );
            _ = c.XFlush(self.display);
            return .consumed;
        }

        fn handleSelectionNotify(self: *Self, notify: c.XSelectionEvent) Result {
            if (!self.request_pending or notify.requestor != self.window or
                notify.selection != self.atoms.selection or notify.target != self.target)
            {
                return .none;
            }
            self.request_pending = false;
            if (notify.property == 0) {
                self.finish(false);
                return .{ .failed = .request_failed };
            }

            var actual_type: c.Atom = 0;
            var actual_format: c_int = 0;
            var item_count: c_ulong = 0;
            var bytes_after: c_ulong = 0;
            var data: [*c]u8 = null;
            const status = c.XGetWindowProperty(
                self.display,
                self.window,
                notify.property,
                0,
                @intCast(max_payload_bytes / 4 + 1),
                c.True,
                self.target,
                &actual_type,
                &actual_format,
                &item_count,
                &bytes_after,
                &data,
            );
            defer {
                if (data != null) _ = c.XFree(data);
            }
            _ = c.XDeleteProperty(self.display, self.window, notify.property);

            if (status != c.Success or actual_type != self.target or actual_format != 8) {
                self.finish(false);
                return .{ .failed = .invalid_payload };
            }
            if (bytes_after != 0 or item_count > max_payload_bytes) {
                self.finish(false);
                return .{ .failed = .payload_too_large };
            }
            if (item_count == 0 or data == null) {
                self.finish(false);
                return .{ .failed = .invalid_payload };
            }

            const payload = data[0..@intCast(item_count)];
            const parsed = parseUriList(std.heap.page_allocator, payload) catch |err| {
                self.finish(false);
                return .{ .failed = if (err == error.OutOfMemory) .out_of_memory else .invalid_payload };
            };
            if (parsed.len == 0) {
                std.heap.page_allocator.free(parsed);
                self.finish(false);
                return .{ .failed = .invalid_payload };
            }

            self.freeFiles();
            self.files_data = parsed;
            self.finish(true);
            return .{ .files = parsed };
        }

        fn findUriListInProperty(self: *Self, source: c.Window) ?c.Atom {
            var actual_type: c.Atom = 0;
            var actual_format: c_int = 0;
            var item_count: c_ulong = 0;
            var bytes_after: c_ulong = 0;
            var data: [*c]u8 = null;
            const status = c.XGetWindowProperty(
                self.display,
                source,
                self.atoms.type_list,
                0,
                max_type_count + 1,
                c.False,
                self.atoms.atom,
                &actual_type,
                &actual_format,
                &item_count,
                &bytes_after,
                &data,
            );
            defer {
                if (data != null) _ = c.XFree(data);
            }
            if (status != c.Success or actual_type != self.atoms.atom or actual_format != 32 or
                bytes_after != 0 or item_count > max_type_count or data == null)
            {
                return null;
            }
            const types: [*]c.Atom = @ptrCast(@alignCast(data));
            for (types[0..@intCast(item_count)]) |atom| {
                if (atom == self.atoms.uri_list) return self.atoms.uri_list;
            }
            return null;
        }

        fn sendClient(self: *Self, destination: c.Window, atom: c.Atom, values: [5]u32) void {
            var reply: c.XEvent = undefined;
            reply.xclient = .{
                .type = c.ClientMessage,
                .serial = 0,
                .send_event = c.True,
                .display = self.display,
                .window = destination,
                .message_type = atom,
                .format = 32,
                .data = .{ .l = .{
                    writeData32(values[0]),
                    writeData32(values[1]),
                    writeData32(values[2]),
                    writeData32(values[3]),
                    writeData32(values[4]),
                } },
            };
            _ = c.XSendEvent(self.display, destination, c.False, 0, &reply);
            _ = c.XFlush(self.display);
        }

        fn finish(self: *Self, success: bool) void {
            const source = self.source;
            if (source != 0 and self.version >= 2) {
                self.sendClient(source, self.atoms.finished, .{
                    @truncate(self.window),
                    if (success) 1 else 0,
                    if (success) @as(u32, @truncate(self.atoms.copy)) else 0,
                    0,
                    0,
                });
            }
            self.clearDrag();
        }

        fn clearDrag(self: *Self) void {
            self.source = 0;
            self.version = 0;
            self.target = 0;
            self.request_pending = false;
        }

        fn freeFiles(self: *Self) void {
            if (self.files_data) |files| freeFileList(std.heap.page_allocator, files);
            self.files_data = null;
        }

        fn intern(display: *c.Display, name: [*:0]const u8) c.Atom {
            return c.XInternAtom(display, name, c.False);
        }
    };
}

fn freeFileList(allocator: std.mem.Allocator, files: []const []const u8) void {
    for (files) |path| allocator.free(path);
    allocator.free(files);
}

fn parseUriList(allocator: std.mem.Allocator, payload: []const u8) error{ OutOfMemory, InvalidUri }![][]const u8 {
    var count: usize = 0;
    var start: usize = 0;
    while (start < payload.len) {
        const end = std.mem.indexOfScalarPos(u8, payload, start, '\n') orelse payload.len;
        var line = payload[start..end];
        if (line.len > 0 and line[line.len - 1] == '\r') line = line[0 .. line.len - 1];
        if (line.len > 0 and line[0] != '#') count += 1;
        if (end == payload.len) break;
        start = end + 1;
    }

    const files = try allocator.alloc([]const u8, count);
    var initialized: usize = 0;
    errdefer {
        for (files[0..initialized]) |path| allocator.free(path);
        allocator.free(files);
    }

    start = 0;
    while (start < payload.len) {
        const end = std.mem.indexOfScalarPos(u8, payload, start, '\n') orelse payload.len;
        var line = payload[start..end];
        if (line.len > 0 and line[line.len - 1] == '\r') line = line[0 .. line.len - 1];
        if (line.len > 0 and line[0] != '#') {
            files[initialized] = try decodeFileUri(allocator, line);
            initialized += 1;
        }
        if (end == payload.len) break;
        start = end + 1;
    }
    return files;
}

fn decodeFileUri(allocator: std.mem.Allocator, uri: []const u8) error{ OutOfMemory, InvalidUri }![]const u8 {
    if (uri.len < 8 or !std.ascii.eqlIgnoreCase(uri[0..7], "file://")) return error.InvalidUri;
    const remainder = uri[7..];
    const slash = std.mem.indexOfScalar(u8, remainder, '/') orelse return error.InvalidUri;
    const authority = remainder[0..slash];
    if (authority.len != 0 and !std.ascii.eqlIgnoreCase(authority, "localhost")) return error.InvalidUri;
    const encoded_path = remainder[slash..];
    if (encoded_path.len == 0 or std.mem.indexOfAny(u8, encoded_path, "?#") != null) return error.InvalidUri;

    var path = try allocator.alloc(u8, encoded_path.len);
    errdefer allocator.free(path);
    var read: usize = 0;
    var written: usize = 0;
    while (read < encoded_path.len) {
        const byte = encoded_path[read];
        const escaped = byte == '%';
        if (escaped) {
            if (read + 2 >= encoded_path.len) return error.InvalidUri;
            const high = hexValue(encoded_path[read + 1]) orelse return error.InvalidUri;
            const low = hexValue(encoded_path[read + 2]) orelse return error.InvalidUri;
            path[written] = high * 16 + low;
            read += 3;
        } else {
            path[written] = byte;
            read += 1;
        }
        if ((escaped and path[written] < 0x20) or (!escaped and path[written] <= 0x20) or
            path[written] == 0x7f or path[written] == '\\') return error.InvalidUri;
        written += 1;
    }

    path = try allocator.realloc(path, written);
    const decoded = path;
    if (decoded[0] != '/' or std.mem.startsWith(u8, decoded, "//") or !std.unicode.utf8ValidateSlice(decoded)) {
        return error.InvalidUri;
    }
    var components = std.mem.splitScalar(u8, decoded, '/');
    while (components.next()) |component| {
        if (std.mem.eql(u8, component, ".") or std.mem.eql(u8, component, "..")) return error.InvalidUri;
    }
    return decoded;
}

fn hexValue(byte: u8) ?u8 {
    return switch (byte) {
        '0'...'9' => byte - '0',
        'a'...'f' => byte - 'a' + 10,
        'A'...'F' => byte - 'A' + 10,
        else => null,
    };
}

fn readData32(value: c_long) u32 {
    return @truncate(@as(c_ulong, @bitCast(value)));
}

fn writeData32(value: u32) c_long {
    return @bitCast(@as(c_ulong, value));
}

fn sendTestClient(comptime c: type, display: *c.Display, destination: c.Window, atom: c.Atom, values: [5]u32) void {
    var event: c.XEvent = undefined;
    event.xclient = .{
        .type = c.ClientMessage,
        .serial = 0,
        .send_event = c.True,
        .display = display,
        .window = destination,
        .message_type = atom,
        .format = 32,
        .data = .{ .l = .{
            writeData32(values[0]),
            writeData32(values[1]),
            writeData32(values[2]),
            writeData32(values[3]),
            writeData32(values[4]),
        } },
    };
    _ = c.XSendEvent(display, destination, c.False, 0, &event);
    _ = c.XFlush(display);
}

test "file URI decoding accepts local paths and escaped UTF-8" {
    const allocator = std.testing.allocator;
    const path = try decodeFileUri(allocator, "file://localhost/tmp/a%20b-%E2%9C%93");
    defer allocator.free(path);
    try std.testing.expectEqualStrings("/tmp/a b-✓", path);
}

test "XDND data words preserve high-bit unsigned values after Xlib sign extension" {
    const signed_extended: c_long = @bitCast(@as(c_ulong, 0xffff_ffff_f123_4567));
    try std.testing.expectEqual(@as(u32, 0xf123_4567), readData32(signed_extended));
    try std.testing.expectEqual(@as(u32, 0x8000_0001), readData32(writeData32(0x8000_0001)));
}

test "file URI decoding rejects remote and traversal paths" {
    const invalid = [_][]const u8{
        "file://example.com/tmp/file",
        "file:///tmp/../secret",
        "file:///tmp/%2e%2e/secret",
        "file:///tmp/%00secret",
        "file:///tmp/%Q0",
        "file:///tmp/has\\slash",
    };
    for (invalid) |uri| {
        try std.testing.expectError(error.InvalidUri, decodeFileUri(std.testing.allocator, uri));
    }
}

test "URI list ignores comments and returns only local file paths" {
    const allocator = std.testing.allocator;
    const files = try parseUriList(allocator, "# file list\r\nfile:///tmp/one\nfile:///tmp/two%20items\r\n");
    defer freeFileList(allocator, files);
    try std.testing.expectEqual(@as(usize, 2), files.len);
    try std.testing.expectEqualStrings("/tmp/one", files[0]);
    try std.testing.expectEqualStrings("/tmp/two items", files[1]);
}

test "drop receiver compiles against Xlib" {
    const c = @cImport({
        @cInclude("X11/Xlib.h");
    });
    const Receiver = Drop(c);
    const init_fn = &Receiver.init;
    const deinit_fn = &Receiver.deinit;
    const handle_fn = &Receiver.handle;
    _ = .{ init_fn, deinit_fn, handle_fn };
}

test "XDND selection returns local paths and completes the drop" {
    const c = @cImport({
        @cInclude("X11/Xlib.h");
    });
    const display = c.XOpenDisplay(null) orelse return error.SkipZigTest;
    defer _ = c.XCloseDisplay(display);

    const root = c.XRootWindow(display, c.XDefaultScreen(display));
    const source = c.XCreateSimpleWindow(display, root, 0, 0, 1, 1, 0, 0, 0);
    defer _ = c.XDestroyWindow(display, source);
    const target = c.XCreateSimpleWindow(display, root, 0, 0, 1, 1, 0, 0, 0);
    defer _ = c.XDestroyWindow(display, target);

    var receiver = try Drop(c).init(display, target);
    defer receiver.deinit();

    const selection = c.XInternAtom(display, "XdndSelection", c.False);
    const uri_list = c.XInternAtom(display, "text/uri-list", c.False);
    const type_list = c.XInternAtom(display, "XdndTypeList", c.False);
    const atom_type = c.XInternAtom(display, "ATOM", c.False);
    const status_atom = c.XInternAtom(display, "XdndStatus", c.False);
    const finished_atom = c.XInternAtom(display, "XdndFinished", c.False);
    const copy_action = c.XInternAtom(display, "XdndActionCopy", c.False);
    const uri_types = [_]c.Atom{uri_list};
    _ = c.XChangeProperty(display, source, type_list, atom_type, 32, c.PropModeReplace, @ptrCast(&uri_types), 1);
    _ = c.XSetSelectionOwner(display, selection, source, c.CurrentTime);
    _ = c.XSync(display, c.False);

    const enter = c.XInternAtom(display, "XdndEnter", c.False);
    const position = c.XInternAtom(display, "XdndPosition", c.False);
    const drop = c.XInternAtom(display, "XdndDrop", c.False);
    sendTestClient(c, display, target, enter, .{ @truncate(source), (5 << 24) | 1, 0, 0, 0 });
    sendTestClient(c, display, target, position, .{ @truncate(source), 0, 0, 0, @truncate(copy_action) });
    sendTestClient(c, display, target, drop, .{ @truncate(source), 0, 0, 0, 0 });
    _ = c.XSync(display, c.False);

    var received: ?[]const []const u8 = null;
    var accepted_status = false;
    var successful_finish = false;
    const deadline = std.time.nanoTimestamp() + std.time.ns_per_s;
    while (std.time.nanoTimestamp() < deadline and (!successful_finish or received == null)) {
        if (c.XPending(display) == 0) {
            std.Thread.sleep(std.time.ns_per_ms);
            continue;
        }
        var event: c.XEvent = undefined;
        _ = c.XNextEvent(display, &event);
        if (event.type == c.SelectionRequest) {
            const request = event.xselectionrequest;
            const payload = "file:///tmp/dropped%20file\r\n";
            _ = c.XChangeProperty(display, request.requestor, request.property, request.target, 8, c.PropModeReplace, payload.ptr, @intCast(payload.len));
            var reply: c.XEvent = undefined;
            reply.xselection = .{
                .type = c.SelectionNotify,
                .serial = 0,
                .send_event = c.True,
                .display = display,
                .requestor = request.requestor,
                .selection = request.selection,
                .target = request.target,
                .property = request.property,
                .time = request.time,
            };
            _ = c.XSendEvent(display, request.requestor, c.False, 0, &reply);
            _ = c.XFlush(display);
            continue;
        }
        if (event.type == c.ClientMessage and event.xclient.message_type == status_atom) {
            accepted_status = (readData32(event.xclient.data.l[1]) & 1) != 0;
        } else if (event.type == c.ClientMessage and event.xclient.message_type == finished_atom) {
            successful_finish = readData32(event.xclient.data.l[1]) != 0;
        }
        switch (receiver.handle(&event)) {
            .files => |files| received = files,
            else => {},
        }
    }

    try std.testing.expect(accepted_status);
    try std.testing.expect(successful_finish);
    const files = received orelse return error.TestTimeout;
    try std.testing.expectEqual(@as(usize, 1), files.len);
    try std.testing.expectEqualStrings("/tmp/dropped file", files[0]);
}
