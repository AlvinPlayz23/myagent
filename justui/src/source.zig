pub const Position = struct { line: usize, column: usize };

/// Offsets are bytes; columns count UTF-8 scalars, starting at one.
pub fn position(source: []const u8, offset: usize) Position {
    var result: Position = .{ .line = 1, .column = 1 };
    var after_cr = false;
    for (source[0..@min(offset, source.len)]) |byte| {
        if (byte == '\r' or (byte == '\n' and !after_cr)) {
            result.line += 1;
            result.column = 1;
        } else if (byte != '\n' and byte & 0xc0 != 0x80) {
            result.column += 1;
        }
        after_cr = byte == '\r';
    }
    return result;
}
