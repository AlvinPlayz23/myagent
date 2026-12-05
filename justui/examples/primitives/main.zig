const std = @import("std");
const justui = @import("justui");
const Window = justui.platform.Window;
const render = justui.render;
const Color = render.Color;
const Rect = render.Rect;

pub fn main() !void {
    var args = try std.process.argsWithAllocator(std.heap.page_allocator);
    defer args.deinit();
    _ = args.next();
    const mode = args.next() orelse "";
    if ((!std.mem.eql(u8, mode, "") and !std.mem.eql(u8, mode, "--benchmark")) or args.next() != null)
        return error.ExpectedNoArgumentsOrBenchmark;
    const benchmark = mode.len != 0;

    var window = try Window.init(.{ .title = "justui / Primitives", .width = 640, .height = 432 });
    defer window.deinit();
    var renderer = try render.Renderer.initForWindow(std.heap.page_allocator, &window);
    defer renderer.deinit();

    if (benchmark) {
        if (window.nextEvent() == .close) return;
        try drawDense(&renderer, window.extent.width, window.extent.height);
        window.present();
        var timer = try std.time.Timer.start();
        const frames = 120;
        for (0..frames) |_| {
            try drawDense(&renderer, window.extent.width, window.extent.height);
            window.present();
        }
        const seconds: f64 = @as(f64, @floatFromInt(timer.read())) / std.time.ns_per_s;
        std.debug.print("10,000 rounded rects/frame: {d:.1} presented fps ({d} frames, vsync extension: {})\n", .{
            frames / seconds, frames, window.synchronized,
        });
        return;
    }

    const pixels = [_]u8{
        255, 222, 142, 255, 240, 126, 114, 255,
        168, 130, 248, 255, 83,  219, 189, 255,
    };
    try renderer.uploadRGBA(2, 2, &pixels);
    while (true) {
        switch (window.nextEvent()) {
            .redraw, .resize => {
                try draw(&renderer, window.extent.width, window.extent.height);
                window.present();
            },
            .close => return,
            else => {},
        }
    }
}

fn draw(r: *render.Renderer, width: u16, height: u16) !void {
    r.begin(width, height, Color.rgb(0x0c1725));
    const panel = Color.rgb(0x1c2c41);
    const border = Color.rgb(0x314868);
    const scale = @min(@as(f32, @floatFromInt(width)) / 640, @as(f32, @floatFromInt(height)) / 432);
    const s: Scale = .{
        .factor = scale,
        .x = (@as(f32, @floatFromInt(width)) - 640 * scale) / 2,
        .y = (@as(f32, @floatFromInt(height)) - 432 * scale) / 2,
    };
    try r.rect(s.rect(24, 24, 592, 384), .{
        .fill = Color.rgb(0x142235),
        .radius = 24 * scale,
        .border_width = 1 * scale,
        .border_color = border,
        .shadow = .{ .color = Color.rgba(0x000000, 0.6), .blur = 14 * scale, .offset_y = 8 * scale },
    }, null);

    for ([_]f32{ 48, 235, 422 }) |x| try r.rect(s.rect(x, 70, 170, 162), .{
        .fill = panel,
        .radius = 16 * scale,
        .border_width = scale,
        .border_color = border,
    }, null);
    for ([_]u24{ 0x5be1bd, 0xffcf79, 0xa382ff }, 0..) |color, i|
        try r.rect(s.rect(49 + @as(f32, @floatFromInt(i)) * 18, 47, 9, 9), .{ .fill = Color.rgb(color), .radius = 5 * scale }, null);

    try r.triangle(s.point(133, 97), s.point(68, 200), s.point(198, 200), Color.rgb(0x5be1bd), null);

    try r.texturedQuad(s.rect(268, 98, 104, 104), .{ .x = 0.25, .y = 0.25, .w = 0.5, .h = 0.5 }, Color.rgb(0xffffff), null);

    try r.rect(s.rect(440, 91, 134, 118), .{
        .fill = Color.rgb(0xa382ff),
        .radius = 23 * scale,
        .border_width = 4 * scale,
        .border_color = Color.rgb(0xd7c9ff),
        .shadow = .{ .color = Color.rgba(0x080b16, 0.85), .blur = 10 * scale, .offset_y = 8 * scale },
    }, null);
    try r.rect(s.rect(48, 253, 544, 130), .{ .fill = panel, .radius = 16 * scale, .border_width = scale, .border_color = border }, null);
    const clip = s.rect(75, 278, 490, 78);
    try r.rect(clip, .{ .fill = Color.rgb(0x243951) }, null);
    const stripes = [_]u24{ 0x5be1bd, 0xa382ff, 0xffcf79, 0x67a8fa, 0xf18a8a, 0x5be1bd };
    for (stripes, 0..) |color, i| {
        const x = 47 + @as(f32, @floatFromInt(i)) * 101;
        const y: f32 = if (i % 2 == 0) 261 else 302;
        try r.rect(s.rect(x, y, 90, 74), .{ .fill = Color.rgb(color), .radius = 18 * scale }, clip);
    }
    r.flush();
}

fn drawDense(r: *render.Renderer, width: u16, height: u16) !void {
    r.begin(width, height, Color.rgb(0x0c1725));
    const w = @as(f32, @floatFromInt(width)) / 100;
    const h = @as(f32, @floatFromInt(height)) / 100;
    const colors = [_]Color{ Color.rgb(0x58debc), Color.rgb(0xa382ff), Color.rgb(0xf7c66f) };
    for (0..100) |row| for (0..100) |col| {
        try r.rect(.{
            .x = @as(f32, @floatFromInt(col)) * w,
            .y = @as(f32, @floatFromInt(row)) * h,
            .w = w * 0.84,
            .h = h * 0.84,
        }, .{ .fill = colors[(col + row) % colors.len], .radius = 1.5 }, null);
    };
    r.flush();
}

const Scale = struct {
    factor: f32,
    x: f32,
    y: f32,

    fn point(self: Scale, x: f32, y: f32) render.Point {
        return .{ .x = self.x + x * self.factor, .y = self.y + y * self.factor };
    }

    fn rect(self: Scale, x: f32, y: f32, w: f32, h: f32) Rect {
        const p = self.point(x, y);
        return .{ .x = p.x, .y = p.y, .w = w * self.factor, .h = h * self.factor };
    }
};
