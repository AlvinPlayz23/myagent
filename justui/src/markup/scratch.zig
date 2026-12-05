const std = @import("std");

/// Comptime-only allocator; no pointer into its storage may escape.
pub const Scratch = struct {
    buffer: []align(64) u8,
    end: usize = 0,

    pub fn allocator(self: *Scratch) std.mem.Allocator {
        return .{ .ptr = self, .vtable = &.{
            .alloc = alloc,
            .resize = std.mem.Allocator.noResize,
            .remap = std.mem.Allocator.noRemap,
            .free = free,
        } };
    }

    fn alloc(raw: *anyopaque, len: usize, alignment: std.mem.Alignment, _: usize) ?[*]u8 {
        const self: *Scratch = @ptrCast(@alignCast(raw));
        const bytes = alignment.toByteUnits();
        if (bytes > 64) return null;
        const start = std.mem.alignForward(usize, self.end, bytes);
        if (start > self.buffer.len or len > self.buffer.len - start) return null;
        self.end = start + len;
        return self.buffer[start..self.end].ptr;
    }

    fn free(_: *anyopaque, _: []u8, _: std.mem.Alignment, _: usize) void {}
};
