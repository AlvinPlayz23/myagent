const std = @import("std");

// Text properties are capped at 16 MiB. INCR and COMPOUND_TEXT are intentionally unsupported.
pub const max_payload_bytes: usize = 16 * 1024 * 1024;

pub const PasteFailure = enum {
    unavailable,
    payload_too_large,
    incremental_transfer_unsupported,
    unsupported_format,
    invalid_utf8,
};

/// Instantiate with the same @cImport tuple used by the owning X11 backend.
pub fn Clipboard(comptime c: type) type {
    return struct {
        const Self = @This();
        const Allocator = std.mem.Allocator;

        pub const Result = union(enum) {
            ignored,
            handled,
            selection_lost,
            paste: []const u8,
            paste_failed: PasteFailure,
        };

        const Atoms = struct {
            clipboard: c.Atom,
            targets: c.Atom,
            utf8_string: c.Atom,
            text: c.Atom,
            string: c.Atom,
            atom: c.Atom,
            text_plain: c.Atom,
            text_plain_utf8: c.Atom,
            property: c.Atom,
            incr: c.Atom,
        };

        display: *c.Display,
        window: c.Window,
        atoms: Atoms,
        payload_limit: usize,
        selection_data: ?[]u8 = null,
        paste_data: ?[]u8 = null,
        owns_selection: bool = false,
        request_pending: bool = false,
        requested_target_index: usize = 0,

        pub fn init(display: *c.Display, window: c.Window) !Self {
            return .{
                .display = display,
                .window = window,
                .payload_limit = requestPayloadLimit(display),
                .atoms = .{
                    .clipboard = intern(display, "CLIPBOARD"),
                    .targets = intern(display, "TARGETS"),
                    .utf8_string = intern(display, "UTF8_STRING"),
                    .text = intern(display, "TEXT"),
                    .string = intern(display, "STRING"),
                    .atom = intern(display, "ATOM"),
                    .text_plain = intern(display, "text/plain"),
                    .text_plain_utf8 = intern(display, "text/plain;charset=utf-8"),
                    .property = intern(display, "JUSTUI_CLIPBOARD"),
                    .incr = intern(display, "INCR"),
                },
            };
        }

        /// The selection contents are owned until replaced, cleared, or lost.
        pub fn copy(self: *Self, text: []const u8) !void {
            if (text.len > self.payload_limit) return error.PayloadTooLarge;
            if (!std.unicode.utf8ValidateSlice(text)) return error.InvalidUtf8;

            const replacement = try std.heap.page_allocator.dupe(u8, text);
            errdefer std.heap.page_allocator.free(replacement);

            _ = c.XSetSelectionOwner(self.display, self.atoms.clipboard, self.window, 0);
            _ = c.XSync(self.display, c.False);
            if (c.XGetSelectionOwner(self.display, self.atoms.clipboard) != self.window)
                return error.ClipboardOwnershipFailed;

            self.freeSelectionData();
            self.selection_data = replacement;
            self.owns_selection = true;
        }

        /// Releases clipboard ownership and discards the local copy.
        pub fn clear(self: *Self) void {
            if (self.owns_selection and c.XGetSelectionOwner(self.display, self.atoms.clipboard) == self.window) {
                _ = c.XSetSelectionOwner(self.display, self.atoms.clipboard, 0, 0);
                _ = c.XFlush(self.display);
            }
            self.owns_selection = false;
            self.freeSelectionData();
        }

        /// Starts a nonblocking paste request. Its result arrives via handle().
        pub fn requestPaste(self: *Self) !void {
            if (self.request_pending) return error.PasteAlreadyPending;
            self.request_pending = true;
            self.requested_target_index = 0;
            self.convertCurrentTarget();
        }

        /// Dispatch X selection events here from the owning X11 event loop.
        /// Paste bytes are borrowed until the next completed paste or deinit.
        pub fn handle(self: *Self, event: *const c.XEvent) Result {
            switch (event.type) {
                c.SelectionRequest => return self.handleSelectionRequest(event.xselectionrequest),
                c.SelectionClear => {
                    const selection_clear = event.xselectionclear;
                    if (selection_clear.window != self.window or selection_clear.selection != self.atoms.clipboard)
                        return .ignored;
                    self.owns_selection = false;
                    self.freeSelectionData();
                    return .selection_lost;
                },
                c.SelectionNotify => return self.handleSelectionNotify(event.xselection),
                else => return .ignored,
            }
        }

        pub fn deinit(self: *Self) void {
            self.clear();
            self.freePasteData();
        }

        fn handleSelectionRequest(self: *Self, request: c.XSelectionRequestEvent) Result {
            if (request.owner != self.window or request.selection != self.atoms.clipboard or
                !self.owns_selection or self.selection_data == null)
                return .ignored;

            const property = if (request.property == 0) request.target else request.property;
            var accepted = false;
            if (request.target == self.atoms.targets) {
                var supported: [7]c.Atom = undefined;
                var count: usize = 0;
                supported[count] = self.atoms.targets;
                count += 1;
                supported[count] = self.atoms.utf8_string;
                count += 1;
                supported[count] = self.atoms.text;
                count += 1;
                supported[count] = self.atoms.text_plain_utf8;
                count += 1;
                supported[count] = self.atoms.text_plain;
                count += 1;
                if (canEncodeLatin1(self.selection_data.?)) {
                    supported[count] = self.atoms.string;
                    count += 1;
                }
                _ = c.XChangeProperty(
                    self.display,
                    request.requestor,
                    property,
                    self.atoms.atom,
                    32,
                    c.PropModeReplace,
                    @ptrCast(&supported),
                    @intCast(count),
                );
                accepted = true;
            } else if (request.target == self.atoms.utf8_string or
                request.target == self.atoms.text or
                request.target == self.atoms.text_plain or
                request.target == self.atoms.text_plain_utf8)
            {
                const property_type = if (request.target == self.atoms.text_plain or
                    request.target == self.atoms.text_plain_utf8)
                    request.target
                else
                    self.atoms.utf8_string;
                _ = c.XChangeProperty(
                    self.display,
                    request.requestor,
                    property,
                    property_type,
                    8,
                    c.PropModeReplace,
                    self.selection_data.?.ptr,
                    @intCast(self.selection_data.?.len),
                );
                accepted = true;
            } else if (request.target == self.atoms.string) {
                if (encodeLatin1(std.heap.page_allocator, self.selection_data.?)) |latin1| {
                    defer std.heap.page_allocator.free(latin1);
                    _ = c.XChangeProperty(
                        self.display,
                        request.requestor,
                        property,
                        self.atoms.string,
                        8,
                        c.PropModeReplace,
                        latin1.ptr,
                        @intCast(latin1.len),
                    );
                    accepted = true;
                } else |_| {}
            }

            var reply: c.XEvent = undefined;
            reply.xselection = .{
                .type = c.SelectionNotify,
                .serial = 0,
                .send_event = c.True,
                .display = self.display,
                .requestor = request.requestor,
                .selection = request.selection,
                .target = request.target,
                .property = if (accepted) property else 0,
                .time = request.time,
            };
            _ = c.XSendEvent(self.display, request.requestor, c.False, 0, &reply);
            _ = c.XFlush(self.display);
            return .handled;
        }

        fn handleSelectionNotify(self: *Self, notify: c.XSelectionEvent) Result {
            if (!self.request_pending or notify.requestor != self.window or
                notify.selection != self.atoms.clipboard)
                return .ignored;

            if (notify.property == 0) {
                self.requested_target_index += 1;
                if (self.requested_target_index >= self.requestTargetCount()) {
                    self.request_pending = false;
                    return .{ .paste_failed = .unavailable };
                }
                self.convertCurrentTarget();
                return .handled;
            }

            var actual_type: c.Atom = 0;
            var actual_format: c_int = 0;
            var item_count: c_ulong = 0;
            var bytes_after: c_ulong = 0;
            var property_data: [*c]u8 = null;
            const status = c.XGetWindowProperty(
                self.display,
                self.window,
                notify.property,
                0,
                @intCast(max_payload_bytes / 4 + 1),
                c.True,
                0,
                &actual_type,
                &actual_format,
                &item_count,
                &bytes_after,
                &property_data,
            );
            defer {
                if (property_data != null) _ = c.XFree(property_data);
            }

            self.request_pending = false;
            if (status != 0 or actual_type == 0)
                return .{ .paste_failed = .unsupported_format };
            if (actual_type == self.atoms.incr)
                return .{ .paste_failed = .incremental_transfer_unsupported };
            if (actual_format != 8)
                return .{ .paste_failed = .unsupported_format };

            const length: usize = @intCast(item_count);
            if (bytes_after != 0 or length > max_payload_bytes)
                return .{ .paste_failed = .payload_too_large };

            const bytes: []const u8 = if (length == 0) &.{} else property_data[0..length];
            const received = if (actual_type == self.atoms.string)
                decodeLatin1(std.heap.page_allocator, bytes) catch |err| return .{ .paste_failed = if (err == error.PayloadTooLarge) .payload_too_large else .unsupported_format }
            else if (actual_type == self.atoms.utf8_string or actual_type == self.atoms.text_plain or
                actual_type == self.atoms.text_plain_utf8 or actual_type == self.atoms.text)
                std.heap.page_allocator.dupe(u8, bytes) catch return .{ .paste_failed = .payload_too_large }
            else
                return .{ .paste_failed = .unsupported_format };

            if (!std.unicode.utf8ValidateSlice(received)) {
                std.heap.page_allocator.free(received);
                return .{ .paste_failed = .invalid_utf8 };
            }
            self.freePasteData();
            self.paste_data = received;
            return .{ .paste = received };
        }

        fn requestTargetCount(_: *const Self) usize {
            return 5;
        }

        fn requestTarget(self: *const Self, index: usize) c.Atom {
            return switch (index) {
                0 => self.atoms.utf8_string,
                1 => self.atoms.text_plain_utf8,
                2 => self.atoms.text_plain,
                3 => self.atoms.text,
                else => self.atoms.string,
            };
        }

        fn convertCurrentTarget(self: *Self) void {
            _ = c.XConvertSelection(
                self.display,
                self.atoms.clipboard,
                self.requestTarget(self.requested_target_index),
                self.atoms.property,
                self.window,
                0,
            );
            _ = c.XFlush(self.display);
        }

        fn freeSelectionData(self: *Self) void {
            if (self.selection_data) |bytes| std.heap.page_allocator.free(bytes);
            self.selection_data = null;
        }

        fn freePasteData(self: *Self) void {
            if (self.paste_data) |bytes| std.heap.page_allocator.free(bytes);
            self.paste_data = null;
        }

        fn intern(display: *c.Display, name: [*:0]const u8) c.Atom {
            return c.XInternAtom(display, name, c.False);
        }

        fn requestPayloadLimit(display: *c.Display) usize {
            var words = c.XExtendedMaxRequestSize(display);
            if (words <= 0) words = c.XMaxRequestSize(display);
            if (words <= 0) return 0;
            const request_bytes = std.math.mul(usize, @intCast(words), 4) catch max_payload_bytes;
            return @min(max_payload_bytes, request_bytes -| 32);
        }
    };
}

fn canEncodeLatin1(bytes: []const u8) bool {
    var index: usize = 0;
    while (index < bytes.len) {
        if (decodeCodepoint(bytes, &index) > 0xff) return false;
    }
    return true;
}

fn encodeLatin1(allocator: Allocator, bytes: []const u8) (Allocator.Error || error{InvalidUtf8})![]u8 {
    var index: usize = 0;
    var count: usize = 0;
    while (index < bytes.len) : (count += 1) {
        if (decodeCodepoint(bytes, &index) > 0xff) return error.InvalidUtf8;
    }
    const output = try allocator.alloc(u8, count);
    index = 0;
    var output_index: usize = 0;
    while (index < bytes.len) {
        output[output_index] = @intCast(decodeCodepoint(bytes, &index));
        output_index += 1;
    }
    return output;
}

fn decodeLatin1(allocator: Allocator, bytes: []const u8) (Allocator.Error || error{PayloadTooLarge})![]u8 {
    var output_length: usize = 0;
    for (bytes) |byte| {
        output_length += if (byte < 0x80) 1 else 2;
        if (output_length > max_payload_bytes) return error.PayloadTooLarge;
    }
    const output = try allocator.alloc(u8, output_length);
    var index: usize = 0;
    for (bytes) |byte| {
        if (byte < 0x80) {
            output[index] = byte;
            index += 1;
        } else {
            output[index] = 0xc0 | (byte >> 6);
            output[index + 1] = 0x80 | (byte & 0x3f);
            index += 2;
        }
    }
    return output;
}

fn decodeCodepoint(bytes: []const u8, index: *usize) u21 {
    const length = std.unicode.utf8ByteSequenceLength(bytes[index.*]) catch unreachable;
    const start = index.*;
    index.* += length;
    return switch (length) {
        1 => bytes[start],
        2 => std.unicode.utf8Decode2(.{ bytes[start], bytes[start + 1] }) catch unreachable,
        3 => std.unicode.utf8Decode3(.{ bytes[start], bytes[start + 1], bytes[start + 2] }) catch unreachable,
        4 => std.unicode.utf8Decode4(.{ bytes[start], bytes[start + 1], bytes[start + 2], bytes[start + 3] }) catch unreachable,
        else => unreachable,
    };
}

const Allocator = std.mem.Allocator;

test "Latin-1 targets preserve valid UTF-8 conversion" {
    const converted = try encodeLatin1(std.testing.allocator, "caf\u{e9}");
    defer std.testing.allocator.free(converted);
    try std.testing.expectEqualSlices(u8, "caf\xe9", converted);
    try std.testing.expect(canEncodeLatin1("caf\u{e9}"));
    try std.testing.expect(!canEncodeLatin1("🌍"));

    const decoded = try decodeLatin1(std.testing.allocator, converted);
    defer std.testing.allocator.free(decoded);
    try std.testing.expectEqualStrings("caf\u{e9}", decoded);
}

test "clipboard serves UTF-8 to another X11 window asynchronously" {
    const c = @cImport({
        @cInclude("X11/Xlib.h");
        @cInclude("X11/Xatom.h");
    });
    const XClipboard = Clipboard(c);

    const display = c.XOpenDisplay(null) orelse return error.SkipZigTest;
    defer _ = c.XCloseDisplay(display);
    const contender_display = c.XOpenDisplay(null) orelse return error.SkipZigTest;
    defer _ = c.XCloseDisplay(contender_display);
    const root = c.XRootWindow(display, c.XDefaultScreen(display));
    const contender_root = c.XRootWindow(contender_display, c.XDefaultScreen(contender_display));
    const owner_window = c.XCreateSimpleWindow(display, root, 0, 0, 1, 1, 0, 0, 0);
    const reader_window = c.XCreateSimpleWindow(display, root, 0, 0, 1, 1, 0, 0, 0);
    const contender_window = c.XCreateSimpleWindow(contender_display, contender_root, 0, 0, 1, 1, 0, 0, 0);
    defer _ = c.XDestroyWindow(display, owner_window);
    defer _ = c.XDestroyWindow(display, reader_window);
    defer _ = c.XDestroyWindow(contender_display, contender_window);

    var owner = try XClipboard.init(display, owner_window);
    defer owner.deinit();
    var reader = try XClipboard.init(display, reader_window);
    defer reader.deinit();
    var contender = try XClipboard.init(contender_display, contender_window);
    defer contender.deinit();

    try owner.copy("hello 🌍");
    try reader.requestPaste();

    var result: XClipboard.Result = .ignored;
    var attempts: usize = 0;
    while (attempts < 2000) : (attempts += 1) {
        if (c.XPending(display) > 0) {
            var event: c.XEvent = undefined;
            _ = c.XNextEvent(display, &event);
            _ = owner.handle(&event);
            result = reader.handle(&event);
            if (result == .paste or result == .paste_failed) break;
        } else {
            std.Thread.sleep(std.time.ns_per_ms);
        }
    }

    switch (result) {
        .paste => |text| try std.testing.expectEqualStrings("hello 🌍", text),
        .paste_failed => |failure| std.debug.panic("clipboard paste failed: {s}", .{@tagName(failure)}),
        else => return error.ClipboardTransferTimedOut,
    }

    try contender.copy("replacement");
    var lost_ownership = false;
    var wait: usize = 0;
    while (wait < 2000 and !lost_ownership) : (wait += 1) {
        while (c.XPending(display) > 0) {
            var event: c.XEvent = undefined;
            _ = c.XNextEvent(display, &event);
            if (owner.handle(&event) == .selection_lost) lost_ownership = true;
        }
        if (!lost_ownership) std.Thread.sleep(std.time.ns_per_ms);
    }
    try std.testing.expect(lost_ownership);
}
