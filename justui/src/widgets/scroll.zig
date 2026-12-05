pub const Scroll = struct {
    offset: f32 = 0,

    pub fn moveBy(self: *Scroll, delta: f32, content: f32, viewport: f32) void {
        if (delta >= 0) {
            self.offset += delta;
        } else if (delta < 0) {
            self.offset += delta;
        }
        self.clamp(content, viewport);
    }

    pub fn clamp(self: *Scroll, content: f32, viewport: f32) void {
        if (!(self.offset >= 0)) self.offset = 0;
        const content_size = if (content > 0) content else 0;
        const viewport_size = if (viewport > 0) viewport else 0;
        const maximum = if (content_size > viewport_size) content_size - viewport_size else 0;
        if (self.offset > maximum) self.offset = maximum;
    }

    pub fn end(self: *Scroll, content: f32, viewport: f32) void {
        const content_size = if (content > 0) content else 0;
        const viewport_size = if (viewport > 0) viewport else 0;
        self.offset = if (content_size > viewport_size) content_size - viewport_size else 0;
        self.clamp(content, viewport);
    }
};

test "scroll offset moves and stays within content bounds" {
    var scroll = Scroll{};
    scroll.moveBy(30, 100, 20);
    try @import("std").testing.expectEqual(@as(f32, 30), scroll.offset);
    scroll.moveBy(500, 100, 20);
    try @import("std").testing.expectEqual(@as(f32, 80), scroll.offset);
    scroll.moveBy(-200, 100, 20);
    try @import("std").testing.expectEqual(@as(f32, 0), scroll.offset);
    scroll.end(8, 20);
    try @import("std").testing.expectEqual(@as(f32, 0), scroll.offset);
}
