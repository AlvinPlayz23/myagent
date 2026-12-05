const std = @import("std");

pub const Selection = struct { start: usize, end: usize };

/// A UTF-8 editor whose caret and selection offsets are byte positions.
/// Navigation treats each Unicode scalar as one step; grapheme clusters are not combined.
pub const Editor = struct {
    allocator: std.mem.Allocator,
    storage: std.ArrayList(u8) = .empty,
    caret: usize = 0,
    selection_anchor: ?usize = null,

    pub fn init(allocator: std.mem.Allocator) Editor {
        return .{ .allocator = allocator };
    }

    pub fn deinit(self: *Editor) void {
        self.storage.deinit(self.allocator);
        self.* = undefined;
    }

    pub fn bytes(self: *const Editor) []const u8 {
        return self.storage.items;
    }

    /// Converts a Unicode scalar offset, as used by AT-SPI, to a byte boundary.
    pub fn byteOffset(self: *const Editor, scalar: usize) ?usize {
        var remaining = scalar;
        for (self.bytes(), 0..) |byte, index| {
            if (byte & 0xc0 == 0x80) continue;
            if (remaining == 0) return index;
            remaining -= 1;
        }
        return if (remaining == 0) self.bytes().len else null;
    }

    pub fn scalarOffset(self: *const Editor, byte: usize) ?usize {
        const value = self.bytes();
        if (byte > value.len or (byte < value.len and value[byte] & 0xc0 == 0x80)) return null;
        var count: usize = 0;
        for (value[0..byte]) |part| if (part & 0xc0 != 0x80) {
            count += 1;
        };
        return count;
    }

    pub fn setSelection(self: *Editor, start: usize, end_offset: usize) void {
        self.setCaret(start, false);
        self.setCaret(end_offset, true);
    }

    /// Replaces text without changing the selection if validation/allocation fails.
    pub fn replace(self: *Editor, start: usize, end_offset: usize, value: []const u8) !void {
        if (start > end_offset or self.scalarOffset(start) == null or self.scalarOffset(end_offset) == null)
            return error.InvalidTextBoundary;
        const previous_caret = self.caret;
        const previous_anchor = self.selection_anchor;
        errdefer {
            self.caret = previous_caret;
            self.selection_anchor = previous_anchor;
        }
        self.setSelection(start, end_offset);
        try self.insert(value);
    }

    pub fn selection(self: *const Editor) ?Selection {
        const anchor = self.selection_anchor orelse return null;
        if (anchor == self.caret) return null;
        return .{
            .start = @min(anchor, self.caret),
            .end = @max(anchor, self.caret),
        };
    }

    pub fn setCaret(self: *Editor, offset: usize, extend: bool) void {
        const next = boundaryAtOrBefore(self.bytes(), @min(offset, self.storage.items.len));
        if (extend) {
            if (self.selection_anchor == null) self.selection_anchor = self.caret;
        } else {
            self.selection_anchor = null;
        }
        self.caret = next;
    }

    pub fn insert(self: *Editor, utf8: []const u8) !void {
        try validateUtf8(utf8);
        const current = self.bytes();
        var aliased_copy: ?[]u8 = null;
        if (utf8.len > 0 and current.len > 0) {
            const source_address = @intFromPtr(utf8.ptr);
            const buffer_address = @intFromPtr(current.ptr);
            if (source_address >= buffer_address and source_address - buffer_address < current.len) {
                aliased_copy = try self.allocator.dupe(u8, utf8);
            }
        }
        defer if (aliased_copy) |copy| self.allocator.free(copy);
        const inserted = if (aliased_copy) |copy| copy else utf8;
        const selected = self.selection();
        const start = if (selected) |range| range.start else self.caret;
        const finish = if (selected) |range| range.end else self.caret;
        const base_len = current.len - (finish - start);
        if (inserted.len > std.math.maxInt(usize) - base_len) return error.OutOfMemory;
        const new_len = base_len + inserted.len;
        try self.storage.ensureTotalCapacity(self.allocator, new_len);

        const tail_len = current.len - finish;
        const buffer = self.storage.allocatedSlice();
        if (tail_len > 0) @memmove(buffer[start + inserted.len .. new_len], buffer[finish .. finish + tail_len]);
        if (inserted.len > 0) @memcpy(buffer[start .. start + inserted.len], inserted);
        self.storage.items.len = new_len;
        self.caret = start + inserted.len;
        self.selection_anchor = null;
    }

    pub fn backspace(self: *Editor) void {
        if (self.selection()) |range| {
            self.removeRange(range.start, range.end);
            return;
        }
        if (self.caret == 0) return;
        self.removeRange(previousBoundary(self.bytes(), self.caret), self.caret);
    }

    pub fn delete(self: *Editor) void {
        if (self.selection()) |range| {
            self.removeRange(range.start, range.end);
            return;
        }
        if (self.caret == self.storage.items.len) return;
        self.removeRange(self.caret, nextBoundary(self.bytes(), self.caret));
    }

    pub fn left(self: *Editor) void {
        if (self.selection()) |range| {
            self.setCaret(range.start, false);
        } else {
            self.setCaret(previousBoundary(self.bytes(), self.caret), false);
        }
    }

    pub fn right(self: *Editor) void {
        if (self.selection()) |range| {
            self.setCaret(range.end, false);
        } else {
            self.setCaret(nextBoundary(self.bytes(), self.caret), false);
        }
    }

    pub fn leftExtend(self: *Editor) void {
        self.setCaret(previousBoundary(self.bytes(), self.caret), true);
    }

    pub fn rightExtend(self: *Editor) void {
        self.setCaret(nextBoundary(self.bytes(), self.caret), true);
    }

    pub fn home(self: *Editor) void {
        const content = self.bytes();
        var start = self.caret;
        while (start > 0 and content[start - 1] != '\n') : (start -= 1) {}
        if (start > 0 and content[start - 1] == '\r') start -= 1;
        self.setCaret(start, false);
    }

    pub fn end(self: *Editor) void {
        const content = self.bytes();
        var finish = self.caret;
        while (finish < content.len and content[finish] != '\n') : (finish += 1) {}
        if (finish > self.caret and content[finish - 1] == '\r') finish -= 1;
        self.setCaret(finish, false);
    }

    pub fn clear(self: *Editor) void {
        self.storage.clearRetainingCapacity();
        self.caret = 0;
        self.selection_anchor = null;
    }

    pub fn selectAll(self: *Editor) void {
        self.selection_anchor = 0;
        self.caret = self.storage.items.len;
    }

    fn removeRange(self: *Editor, start: usize, finish: usize) void {
        const tail_len = self.storage.items.len - finish;
        std.mem.copyForwards(u8, self.storage.items[start .. start + tail_len], self.storage.items[finish .. finish + tail_len]);
        self.storage.items.len -= finish - start;
        self.caret = start;
        self.selection_anchor = null;
    }
};

fn validateUtf8(bytes: []const u8) error{InvalidUtf8}!void {
    var index: usize = 0;
    while (index < bytes.len) {
        const width = scalarWidth(bytes, index) orelse return error.InvalidUtf8;
        index += width;
    }
}

fn scalarWidth(bytes: []const u8, index: usize) ?usize {
    const first = bytes[index];
    if (first <= 0x7f) return 1;
    if (first >= 0xc2 and first <= 0xdf) {
        if (index + 1 < bytes.len and isContinuation(bytes[index + 1])) return 2;
        return null;
    }
    if (first >= 0xe0 and first <= 0xef) {
        if (index + 2 >= bytes.len) return null;
        const second = bytes[index + 1];
        const third = bytes[index + 2];
        if (!isContinuation(third)) return null;
        if (first == 0xe0) return if (second >= 0xa0 and second <= 0xbf) 3 else null;
        if (first == 0xed) return if (second >= 0x80 and second <= 0x9f) 3 else null;
        return if (isContinuation(second)) 3 else null;
    }
    if (first >= 0xf0 and first <= 0xf4) {
        if (index + 3 >= bytes.len) return null;
        const second = bytes[index + 1];
        if (!isContinuation(bytes[index + 2]) or !isContinuation(bytes[index + 3])) return null;
        if (first == 0xf0) return if (second >= 0x90 and second <= 0xbf) 4 else null;
        if (first == 0xf4) return if (second >= 0x80 and second <= 0x8f) 4 else null;
        return if (isContinuation(second)) 4 else null;
    }
    return null;
}

fn isContinuation(byte: u8) bool {
    return byte & 0xc0 == 0x80;
}

fn boundaryAtOrBefore(bytes: []const u8, offset: usize) usize {
    var boundary = offset;
    while (boundary > 0 and boundary < bytes.len and isContinuation(bytes[boundary])) : (boundary -= 1) {}
    return boundary;
}

fn previousBoundary(bytes: []const u8, offset: usize) usize {
    if (offset == 0) return 0;
    var previous = offset - 1;
    while (previous > 0 and isContinuation(bytes[previous])) : (previous -= 1) {}
    return previous;
}

fn nextBoundary(bytes: []const u8, offset: usize) usize {
    if (offset >= bytes.len) return bytes.len;
    return offset + (scalarWidth(bytes, offset) orelse 1);
}

test "editor inserts, navigates, and deletes by Unicode scalar" {
    var editor = Editor.init(std.testing.allocator);
    defer editor.deinit();

    try editor.insert("Aé🧭B");
    try std.testing.expectEqual(@as(usize, 8), editor.caret);
    editor.left();
    try std.testing.expectEqual(@as(usize, 7), editor.caret);
    editor.backspace();
    try std.testing.expectEqualStrings("AéB", editor.bytes());
    editor.setCaret(2, false);
    try std.testing.expectEqual(@as(usize, 1), editor.caret);
    editor.delete();
    try std.testing.expectEqualStrings("AB", editor.bytes());
}

test "editor selection replacement and line navigation" {
    var editor = Editor.init(std.testing.allocator);
    defer editor.deinit();

    try editor.insert("one\ntwo");
    editor.setCaret(1, false);
    editor.setCaret(6, true);
    const selected = editor.selection().?;
    try std.testing.expectEqual(@as(usize, 1), selected.start);
    try std.testing.expectEqual(@as(usize, 6), selected.end);
    try editor.insert("X");
    try std.testing.expectEqualStrings("oXo", editor.bytes());
    editor.home();
    try std.testing.expectEqual(@as(usize, 0), editor.caret);
    editor.end();
    try std.testing.expectEqual(@as(usize, 3), editor.caret);
}

test "editor rejects malformed UTF-8 without changing text" {
    var editor = Editor.init(std.testing.allocator);
    defer editor.deinit();
    try editor.insert("safe");

    try std.testing.expectError(error.InvalidUtf8, editor.insert("\xff"));
    try std.testing.expectEqualStrings("safe", editor.bytes());
}

test "editor can insert a slice of its existing contents" {
    var editor = Editor.init(std.testing.allocator);
    defer editor.deinit();
    try editor.insert("abc");
    editor.setCaret(1, false);
    try editor.insert(editor.bytes()[0..2]);
    try std.testing.expectEqualStrings("aabbc", editor.bytes());
}

test "UTF-8 scalar offsets and validated replacement preserve edit state" {
    var editor = Editor.init(std.testing.allocator);
    defer editor.deinit();
    try editor.insert("aé🌲");
    try std.testing.expectEqual(@as(?usize, 3), editor.byteOffset(2));
    try std.testing.expectEqual(@as(?usize, 7), editor.byteOffset(3));
    try std.testing.expectEqual(@as(?usize, null), editor.byteOffset(4));
    try std.testing.expectEqual(@as(?usize, 2), editor.scalarOffset(3));
    try std.testing.expectEqual(@as(?usize, null), editor.scalarOffset(2));
    try std.testing.expectError(error.InvalidTextBoundary, editor.replace(2, 3, ""));
    try editor.replace(1, 3, "ø");
    try std.testing.expectEqualStrings("aø🌲", editor.bytes());
    try std.testing.expectEqual(@as(usize, 3), editor.caret);
}
