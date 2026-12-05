const std = @import("std");
const justui = @import("justui");
const platform = justui.platform;
const render = justui.render;
const widgets = justui.widgets;
const accessibility = justui.accessibility;
const Shaped = justui.shaped.Text;
const Color = render.Color;
const Rect = render.Rect;
const Point = platform.Point;

const frost = Color.rgb(0xeaf3f3);
const snow = Color.rgb(0xf9fdfc);
const ink = Color.rgb(0x23354c);
const quiet = Color.rgb(0x4e6373);
const divider = Color.rgb(0xcbdcde);
const station = Color.rgb(0x362c50);
const pale = Color.rgb(0xdbcfe9);
const signal = Color.rgb(0xf5a88f);
const bay = Color.rgb(0x426289);
const teal = Color.rgb(0x1e645e);
const dark_teal = Color.rgb(0x143b38);
const transparent = Color.transparent;

const history_count = 100_000;
const row_height = 68;
const overline: f32 = 12;

const SignalMark =
    \\<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40">
    \\  <path fill="#f5a88f" d="M4 36 19 4h3L9 36zm13 0 11-23h3L21 36zm12 0 7-14h3l-6 14z"/>
    \\</svg>
;

const Message = struct {
    sender: []const u8,
    body: []const u8,
    time: []const u8,
    outgoing: bool = false,
};

const recent = [_]Message{
    .{ .sender = "Mara Chen", .time = "07:58", .body = "The lower trail is clear; light frost above the second crossing." },
    .{ .sender = "Inez / Lookout", .time = "08:03", .body = "Two hikers headed up from Aspen Gate. They have the revised map." },
    .{ .sender = "Base relay", .time = "08:06", .body = "Weather window through noon. Next check-in at half past." },
    .{ .sender = "Mara Chen", .time = "08:09", .body = "Bridge flags are up. Follow the orange markers past the junction. 🧭" },
    .{ .sender = "Samir Haddad", .time = "08:11", .body = "North ridge clear / المسار مفتوح للتنزه" },
    .{ .sender = "Inez / Lookout", .time = "08:14", .body = "Spare batteries at the blue cache. Take one if your radio is low." },
    .{ .sender = "Mara Chen", .time = "08:18", .body = "I'm at the overlook. Can someone confirm the south trail handoff?" },
};

const Keys = enum { input, send, follow, scale };
const draft_limit = 512;
const Drag = enum { selection, scrollbar, scale };

const Chat = struct {
    allocator: std.mem.Allocator,
    editor: widgets.input.Editor,
    scroll: widgets.scroll.Scroll = .{},
    sent: std.ArrayList([]const u8) = .empty,
    focus: Keys = .input,
    pointer: ?Point = null,
    press: ?Keys = null,
    drag: ?Drag = null,
    follow: widgets.control.Checkbox = .{ .checked = true },
    scale: widgets.control.Slider = widgets.control.Slider.init(13, 17, 15),
    send_button: widgets.control.Button = .{},
    x_offset: f32 = 0,

    fn init(allocator: std.mem.Allocator) Chat {
        return .{ .allocator = allocator, .editor = widgets.input.Editor.init(allocator) };
    }

    fn deinit(self: *Chat) void {
        for (self.sent.items) |body| self.allocator.free(body);
        self.sent.deinit(self.allocator);
        self.editor.deinit();
    }

    fn count(self: *const Chat) usize {
        return history_count + self.sent.items.len;
    }

    fn content(self: *const Chat) f32 {
        return number(self.count()) * row_height;
    }

    fn message(self: *const Chat, index: usize, clock: []u8) Message {
        if (index >= history_count)
            return .{ .sender = "You", .time = "Just now", .body = self.sent.items[index - history_count], .outgoing = true };
        const recent_start = history_count - recent.len;
        if (index >= recent_start) return recent[index - recent_start];
        const hour = index / 60 % 24;
        const time = std.fmt.bufPrint(clock, "{d:0>2}:{d:0>2}", .{ hour, index % 60 }) catch unreachable;
        return switch (index % 4) {
            0 => .{ .sender = "Base relay", .time = time, .body = "Routine check-in received at the station." },
            1 => .{ .sender = "Mara Chen", .time = time, .body = "Trail markers checked. No changes at the west crossing." },
            2 => .{ .sender = "Samir Haddad", .time = time, .body = "Cache inventory updated. Spare maps are under the lid." },
            else => .{ .sender = "Inez / Lookout", .time = time, .body = "Visibility steady. Radio signal holds through the valley." },
        };
    }

    fn send(self: *Chat, viewport: f32) !void {
        const trimmed = std.mem.trim(u8, self.editor.bytes(), " \r\n\t");
        if (trimmed.len == 0) return;
        const body = try self.allocator.dupe(u8, trimmed);
        errdefer self.allocator.free(body);
        try self.sent.append(self.allocator, body);
        self.editor.clear();
        self.x_offset = 0;
        if (self.follow.checked) self.scroll.end(self.content(), viewport);
        self.focus = .input;
    }

    fn moveLog(self: *Chat, delta: f32, viewport: f32) void {
        self.scroll.moveBy(delta, self.content(), viewport);
    }
};

const Geometry = struct {
    w: f32,
    h: f32,
    side: f32,
    gutter: f32,
    header: Rect,
    log: Rect,
    input: Rect,
    send: Rect,
    follow: Rect,
    scale: Rect,
    rail: Rect,
    jump: Rect,

    fn init(extent: platform.WindowExtent) Geometry {
        const w: f32 = @floatFromInt(extent.width);
        const h: f32 = @floatFromInt(extent.height);
        const side: f32 = if (w >= 740) 236 else 0;
        const gutter: f32 = if (w >= 490) 30 else 14;
        const footer = @max(115, h - 84);
        const button_width: f32 = if (w >= 490) 92 else 64;
        const input_width = @max(0, w - side - gutter * 2 - button_width - 10);
        return .{
            .w = w,
            .h = h,
            .side = side,
            .gutter = gutter,
            .header = .{ .x = side, .y = 0, .w = @max(0, w - side), .h = 105 },
            .log = .{ .x = side, .y = 137, .w = @max(0, w - side), .h = @max(0, footer - 137) },
            .input = .{ .x = side + gutter, .y = footer + 14, .w = input_width, .h = 42 },
            .send = .{ .x = side + gutter + input_width + 10, .y = footer + 14, .w = button_width, .h = 42 },
            .follow = .{ .x = 25, .y = @max(290, h - 142), .w = 180, .h = 28 },
            .scale = .{ .x = 25, .y = @max(322, h - 92), .w = 178, .h = 30 },
            .rail = .{ .x = w - 14, .y = 145, .w = 6, .h = @max(0, footer - 154) },
            .jump = .{ .x = @max(side, w - gutter - 110), .y = 112, .w = 110, .h = 18 },
        };
    }

    fn editorClip(self: Geometry) Rect {
        return .{ .x = self.input.x + 12, .y = self.input.y + 3, .w = @max(0, self.input.w - 24), .h = self.input.h - 6 };
    }

    fn target(self: Geometry, point: Point) ?Keys {
        if (contains(self.input, point)) return .input;
        if (contains(self.send, point)) return .send;
        if (self.side > 0 and self.h >= 380 and contains(self.follow, point)) return .follow;
        if (self.side > 0 and self.h >= 380 and contains(self.scale, point)) return .scale;
        return null;
    }
};

const Face = struct {
    font: Shaped,

    fn draw(self: *Face, r: *render.Renderer, value: []const u8, x: f32, y: f32, size: f32, color: Color, clip: ?Rect) !void {
        try self.font.draw(r, value, .{ .x = x, .y = y, .w = 0, .h = 0 }, size, color, clip);
    }

    fn right(self: *Face, r: *render.Renderer, value: []const u8, x: f32, y: f32, size: f32, color: Color) !void {
        try self.draw(r, value, x - try self.font.measure(value, size), y, size, color, null);
    }
};

pub fn main() !void {
    const allocator = std.heap.page_allocator;
    var window = try platform.Window.init(.{ .title = "justui / Switchback", .width = 1030, .height = 629, .enable_clipboard = true, .enable_file_drop = true });
    defer window.deinit();
    var renderer = try render.Renderer.init(allocator);
    defer renderer.deinit();

    const regular_path: [:0]const u8 = "/usr/share/fonts/truetype/lato/Lato-Regular.ttf";
    const emoji_path: [:0]const u8 = "/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf";
    const outline_path: [:0]const u8 = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf";
    var face: Face = .{ .font = try Shaped.initWithFallback(allocator, regular_path, outline_path, emoji_path) };
    defer face.font.deinit();
    var mark = try widgets.media.Image.fromSvg(allocator, SignalMark, 40, 40);
    defer mark.deinit();

    const requested = if (std.posix.getenv("JUSTUI_ACCESSIBILITY")) |value| std.mem.eql(u8, value, "1") else false;
    const bridge = if (requested) accessibility.Bridge.init(allocator, "justui / Switchback") catch |err| blk: {
        std.log.warn("AT-SPI not available: {s}", .{@errorName(err)});
        break :blk null;
    } else null;
    defer if (bridge) |target| target.deinit();

    var chat = Chat.init(allocator);
    defer chat.deinit();
    chat.scroll.end(chat.content(), Geometry.init(window.extent).log.h);
    var needs_frame = true;
    while (true) {
        const geometry = Geometry.init(window.extent);
        chat.scroll.clamp(chat.content(), geometry.log.h);
        if ((geometry.side == 0 or geometry.h < 380) and (chat.focus == .follow or chat.focus == .scale))
            chat.focus = .input;
        if (bridge) |target| {
            target.pump();
            for (0..64) |_| {
                var request = target.takeRequest() orelse break;
                defer request.deinit(allocator);
                needs_frame = (try applyAccessibleRequest(&chat, &window, geometry, request)) or needs_frame;
            }
        }
        if (needs_frame) {
            try draw(&renderer, &face, &mark, &chat, geometry, window.extent);
            window.present();
            if (bridge) |target| try publishChat(target, &window, &chat, geometry);
            needs_frame = false;
        }
        const event = if (bridge != null)
            (try window.nextEventTimeout(30)) orelse continue
        else
            window.nextEvent();
        needs_frame = true;
        switch (event) {
            .close => return,
            .resize => if (chat.follow.checked and chat.content() - geometry.log.h - chat.scroll.offset < 1) {
                chat.scroll.end(chat.content(), Geometry.init(window.extent).log.h);
            },
            else => try handle(&chat, &face, &window, geometry, event),
        }
    }
}

fn draw(
    r: *render.Renderer,
    face: *Face,
    mark: *const widgets.media.Image,
    chat: *Chat,
    g: Geometry,
    extent: platform.WindowExtent,
) !void {
    r.begin(extent.width, extent.height, frost);
    if (g.side > 0) try sidebar(r, face, mark, chat, g);
    const left = g.header.x + g.gutter;
    const right = g.w - g.gutter;

    try panel(r, g.header, snow, 0, null);
    try face.draw(r, "North Ridge relay", left, 23, if (g.w < 410) 26 else 34, ink, g.header);
    try face.draw(r, "Trail crew dispatch", left + 1, 69, 14, quiet, g.header);
    const live_x = right - 67;
    if (right - left >= 350) {
        try panel(r, .{ .x = live_x, .y = 33, .w = 67, .h = 24 }, Color.rgb(0xdcefea), 12, null);
        try panel(r, .{ .x = live_x + 10, .y = 42, .w = 6, .h = 6 }, teal, 3, null);
        try face.draw(r, "On air", live_x + 24, 36, 12, teal, null);
    }
    try rule(r, g.side, 104, g.w - g.side, divider);
    try face.draw(r, if (g.w >= 490) "Dispatch history • 100,000 archived" else "Dispatch history", left, 113, overline, quiet, null);
    if (chat.content() - g.log.h - chat.scroll.offset > row_height)
        try face.right(r, "Jump to latest", right, 113, overline, teal);

    const visible = widgets.list.visible(chat.count(), row_height, g.log.h, chat.scroll.offset, 1);
    const rail_x = left + 5;
    const message_x = left + 27;
    try panel(r, .{ .x = rail_x, .y = g.log.y, .w = 1, .h = g.log.h }, divider, 0, null);
    for (visible.start..visible.end) |index| {
        const y = g.log.y + number(index) * row_height - chat.scroll.offset;
        var clock: [5]u8 = undefined;
        const message = chat.message(index, &clock);
        const marker = if (message.outgoing) bay else if (index % 3 == 0) teal else Color.rgb(0x748b96);
        try r.rect(.{ .x = rail_x - 3, .y = y + 17, .w = 7, .h = 7 }, .{ .fill = marker, .radius = 3.5 }, g.log);
        try face.draw(r, message.sender, message_x, y + 8, 14, marker, g.log);
        if (right - left >= 260) {
            const time_w = try face.font.measure(message.time, 11);
            try face.draw(r, message.time, right - time_w, y + 11, 11, quiet, g.log);
        }
        try drawMessage(face, r, message.body, message_x, y + 32, @max(0, right - message_x), chat.scale.value, g.log);
        try r.rect(.{ .x = message_x, .y = y + 65, .w = @max(0, right - message_x), .h = 1 }, .{ .fill = divider }, g.log);
    }
    if (thumb(g, chat)) |scrollbar| {
        try panel(r, g.rail, Color.rgb(0xd8e5e6), 3, null);
        try panel(r, scrollbar, if (chat.drag == .scrollbar) bay else Color.rgb(0x809aa3), 3, null);
    }
    try composer(r, face, chat, g);
    r.flush();
}

fn drawMessage(face: *Face, r: *render.Renderer, body: []const u8, x: f32, y: f32, width: f32, size: f32, clip: Rect) !void {
    const value_clip = intersection(clip, .{ .x = x, .y = y, .w = width, .h = row_height - 34 });
    if (value_clip.w <= 0 or value_clip.h <= 0) return;
    if (try face.font.measure(body, size) <= width) {
        try face.draw(r, body, x, y, size, ink, value_clip);
        return;
    }
    var cursor = body.len;
    while (std.mem.lastIndexOfScalar(u8, body[0..cursor], ' ')) |space| {
        if (try face.font.measure(body[0..space], size) <= width) {
            try face.draw(r, body[0..space], x, y, size, ink, value_clip);
            try face.draw(r, body[space + 1 ..], x, y + size * 1.1, size, ink, value_clip);
            return;
        }
        cursor = space;
    }
    try face.draw(r, body, x, y, size, ink, value_clip);
}

fn sidebar(r: *render.Renderer, face: *Face, mark: *const widgets.media.Image, chat: *const Chat, g: Geometry) !void {
    try panel(r, .{ .x = 0, .y = 0, .w = g.side, .h = g.h }, station, 0, null);
    try mark.draw(r, .{ .x = 25, .y = 26, .w = 32, .h = 32 }, null);
    try face.draw(r, "Switchback", 25, 64, 26, snow, null);
    try face.draw(r, "Field radio log", 26, 100, 13, pale, null);
    try rule(r, 25, 137, 186, Color.rgb(0x615574));

    try panel(r, .{ .x = 18, .y = 159, .w = 200, .h = 46 }, Color.rgb(0x493d62), 7, null);
    try panel(r, .{ .x = 18, .y = 166, .w = 3, .h = 32 }, signal, 1, null);
    try face.draw(r, "Dispatch", 32, 169, 17, snow, null);
    try face.right(r, "Live", 203, 172, 12, signal);
    try face.draw(r, "North Ridge trail crew", 27, 222, 13, pale, null);
    try face.draw(r, "Radio check every half hour.", 27, 244, 12, pale, null);

    if (g.h >= 380) {
        try rule(r, 25, g.follow.y - 17, 186, Color.rgb(0x615574));
        const check_rect = Rect{ .x = g.follow.x, .y = g.follow.y + 5, .w = 18, .h = 18 };
        try r.rect(check_rect, .{
            .fill = if (chat.follow.checked) signal else transparent,
            .radius = 4,
            .border_width = if (chat.focus == .follow) 2 else 1,
            .border_color = if (chat.focus == .follow) snow else signal,
        }, null);
        if (chat.follow.checked) try face.draw(r, "✓", check_rect.x + 3, check_rect.y + 1, 13, station, null);
        try face.draw(r, "Follow latest", 53, g.follow.y + 4, 14, snow, null);
        try face.draw(r, "Text size", g.scale.x, g.scale.y - 18, 12, pale, null);
        try panel(r, .{ .x = g.scale.x, .y = g.scale.y + 10, .w = g.scale.w, .h = 4 }, Color.rgb(0x75658b), 2, null);
        const progress = chat.scale.normalized();
        try panel(r, .{ .x = g.scale.x, .y = g.scale.y + 10, .w = g.scale.w * progress, .h = 4 }, signal, 2, null);
        try r.rect(.{ .x = g.scale.x + g.scale.w * progress - 6, .y = g.scale.y + 6, .w = 12, .h = 12 }, .{
            .fill = signal,
            .radius = 6,
            .border_width = if (chat.focus == .scale) 2 else 0,
            .border_color = snow,
        }, null);
    }
}

fn composer(r: *render.Renderer, face: *Face, chat: *Chat, g: Geometry) !void {
    try panel(r, .{ .x = g.side, .y = g.input.y - 14, .w = g.w - g.side, .h = 84 }, snow, 0, null);
    try rule(r, g.side, g.input.y - 14, g.w - g.side, divider);
    try r.rect(g.input, .{
        .fill = Color.rgb(0xf0f7f6),
        .radius = 8,
        .border_width = if (chat.focus == .input) 2 else 1,
        .border_color = if (chat.focus == .input) teal else divider,
    }, null);
    const text_clip = g.editorClip();
    const y = g.input.y + 10;
    const text = chat.editor.bytes();
    const size: f32 = 15;
    const caret = try face.font.caretX(text, size, chat.editor.caret);
    if (caret - chat.x_offset > text_clip.w - 2) chat.x_offset = @max(0, caret - text_clip.w + 2);
    if (caret < chat.x_offset) chat.x_offset = caret;
    const x = text_clip.x - chat.x_offset;
    if (chat.editor.selection()) |selection| {
        const rects = try face.font.selectionRects(text, .{ .start = selection.start, .end = selection.end }, size);
        defer chat.allocator.free(rects);
        for (rects) |box| try r.rect(.{ .x = x + box.x, .y = y, .w = box.w, .h = 19 }, .{
            .fill = Color.rgb(0xc2e4da),
            .radius = 2,
        }, text_clip);
    }
    if (text.len == 0)
        try face.draw(r, "Message the trail crew", text_clip.x + (if (chat.focus == .input) @as(f32, 4) else 0), y, size, quiet, text_clip)
    else
        try face.draw(r, text, x, y, size, ink, text_clip);
    if (chat.focus == .input) try r.rect(.{ .x = x + caret, .y = y + 3, .w = 1, .h = 17 }, .{ .fill = teal }, text_clip);
    const hovered = if (chat.pointer) |point| contains(g.send, point) else false;
    const ready = std.mem.trim(u8, text, " \t").len != 0;
    try r.rect(g.send, .{
        .fill = if (!ready) Color.rgb(0xd7e6e4) else if (chat.send_button.pressed and hovered) teal else if (hovered) bay else dark_teal,
        .radius = 8,
        .border_width = if (chat.focus == .send) 2 else 0,
        .border_color = teal,
    }, null);
    const send_width = try face.font.measure("Send", 14);
    try face.draw(r, "Send", g.send.x + (g.send.w - send_width) / 2, g.send.y + 11, 14, if (ready) snow else quiet, g.send);
    if (g.w >= 490) try face.draw(r, "Enter to send", g.input.x, g.input.y + 49, 10, quiet, null);
}

fn handle(chat: *Chat, face: *Face, window: *platform.Window, g: Geometry, event: platform.Event) !void {
    switch (event) {
        .redraw, .resize, .close, .moved, .focus_gained => {},
        .pointer_move => |point| {
            chat.pointer = point;
            if (chat.drag) |drag| switch (drag) {
                .selection => try caretFromPointer(chat, face, g, point, true),
                .scrollbar => dragScroll(chat, g, point.y),
                .scale => setScale(chat, g, point.x),
            };
        },
        .pointer_down => |p| {
            chat.pointer = p;
            if (contains(g.jump, p) and chat.content() - g.log.h - chat.scroll.offset > row_height) {
                chat.scroll.end(chat.content(), g.log.h);
                return;
            }
            if (contains(g.rail, p)) {
                chat.drag = .scrollbar;
                dragScroll(chat, g, p.y);
                return;
            }
            if (g.target(p)) |target| {
                chat.focus = target;
                chat.press = target;
                switch (target) {
                    .input => {
                        chat.drag = .selection;
                        try caretFromPointer(chat, face, g, p, false);
                    },
                    .scale => {
                        chat.drag = .scale;
                        setScale(chat, g, p.x);
                    },
                    .send => chat.send_button.press(),
                    .follow => {},
                }
            }
        },
        .pointer_up => |p| {
            chat.pointer = p;
            chat.drag = null;
            if (chat.press) |target| {
                const inside = g.target(p) == target;
                if (target == .send and chat.send_button.release(inside))
                    try activate(chat, g, target);
                if (target == .follow and inside) try activate(chat, g, target);
            }
            chat.press = null;
        },
        .pointer_leave => chat.pointer = null,
        .focus_lost => {
            chat.pointer = null;
            chat.drag = null;
            chat.press = null;
            chat.send_button.cancel();
        },
        .wheel => |wheel| if (contains(g.log, .{ .x = wheel.x, .y = wheel.y })) {
            chat.moveLog(wheel.lines * row_height * 0.6, g.log.h);
        },
        .page_up => chat.moveLog(-g.log.h * 0.9, g.log.h),
        .page_down => chat.moveLog(g.log.h * 0.9, g.log.h),
        .tab => |reverse| {
            const count: u8 = if (g.side > 0 and g.h >= 380) 4 else 2;
            const i = @intFromEnum(chat.focus) % count;
            chat.focus = @enumFromInt(if (reverse) (i + count - 1) % count else (i + 1) % count);
        },
        .activate => try activate(chat, g, chat.focus),
        .activate_space => if (chat.focus != .input) try activate(chat, g, chat.focus),
        .text_input => |input| if (chat.focus == .input) try insertDraft(chat, input.slice()),
        .clipboard_paste => |value| if (chat.focus == .input) try insertDraft(chat, value),
        .clipboard_command => |command| if (chat.focus == .input) try edit(chat, window, command),
        .files_dropped => |files| {
            chat.focus = .input;
            for (files) |path| {
                const name = std.fs.path.basename(path);
                if (!std.unicode.utf8ValidateSlice(name)) continue;
                if (chat.editor.bytes().len > 0 and chat.editor.bytes().len + name.len < draft_limit)
                    try insertDraft(chat, " ");
                try insertDraft(chat, name);
            }
        },
        .context_menu => |menu| if (contains(g.input, menu.point)) {
            chat.focus = .input;
            if (justui.native_menu.editMenu(menu.screen_x, menu.screen_y, chat.editor.selection() != null) catch null) |action|
                try edit(chat, window, switch (action) {
                    .cut => .cut,
                    .copy => .copy,
                    .paste => .paste,
                    .select_all => .select_all,
                });
        },
        .backspace => if (chat.focus == .input) chat.editor.backspace(),
        .delete => if (chat.focus == .input) chat.editor.delete(),
        .left => |extend| if (chat.focus == .input) {
            if (extend) chat.editor.leftExtend() else chat.editor.left();
        } else if (chat.focus == .scale) {
            chat.scale.step(-1, 1);
        },
        .right => |extend| if (chat.focus == .input) {
            if (extend) chat.editor.rightExtend() else chat.editor.right();
        } else if (chat.focus == .scale) {
            chat.scale.step(1, 1);
        },
        .home => |extend| if (chat.focus == .input) chat.editor.setCaret(0, extend),
        .end => |extend| if (chat.focus == .input) chat.editor.setCaret(chat.editor.bytes().len, extend),
    }
}

fn edit(chat: *Chat, window: *platform.Window, command: platform.ClipboardCommand) !void {
    switch (command) {
        .select_all => chat.editor.selectAll(),
        .copy, .cut => if (chat.editor.selection()) |selection| {
            try window.copyTextToClipboard(chat.editor.bytes()[selection.start..selection.end]);
            if (command == .cut) chat.editor.delete();
        },
        .paste => window.requestClipboardText() catch |err| switch (err) {
            error.PasteAlreadyPending => {},
            else => return err,
        },
    }
}

fn visibleMessageName(allocator: std.mem.Allocator, message: Message) ![]const u8 {
    return std.fmt.allocPrint(allocator, "{s}, {s}: {s}", .{ message.sender, message.time, message.body });
}

fn accessibleBounds(rect: Rect) accessibility.Rect {
    return .{
        .x = @intFromFloat(@round(rect.x)),
        .y = @intFromFloat(@round(rect.y)),
        .width = @intFromFloat(@round(@max(0, rect.w))),
        .height = @intFromFloat(@round(@max(0, rect.h))),
    };
}

fn publishChat(bridge: *accessibility.Bridge, window: *const platform.Window, chat: *const Chat, g: Geometry) !void {
    const origin = window.screenOrigin();
    bridge.setWindowBounds(.{ .x = origin.x, .y = origin.y, .width = window.extent.width, .height = window.extent.height });
    var arena = std.heap.ArenaAllocator.init(chat.allocator);
    defer arena.deinit();
    const a = arena.allocator();
    var items: std.ArrayList(accessibility.Item) = .empty;
    try items.append(a, .{ .id = "relay", .role = .heading, .name = "North Ridge relay", .bounds = accessibleBounds(g.header) });
    try items.append(a, .{ .id = "history", .role = .list, .name = "Dispatch history", .bounds = accessibleBounds(g.log) });
    const visible = widgets.list.visible(chat.count(), row_height, g.log.h, chat.scroll.offset, 0);
    for (visible.start..visible.end) |index| {
        var clock: [5]u8 = undefined;
        const y = g.log.y + number(index) * row_height - chat.scroll.offset;
        try items.append(a, .{
            .id = try std.fmt.allocPrint(a, "message_{d}", .{index}),
            .parent = "history",
            .role = .list_item,
            .name = try visibleMessageName(a, chat.message(index, &clock)),
            .bounds = accessibleBounds(intersection(g.log, .{ .x = g.log.x, .y = y, .w = g.log.w, .h = row_height })),
        });
    }
    try items.append(a, .{
        .id = "composer",
        .role = .text,
        .name = "Message the trail crew",
        .text = .{
            .bytes = chat.editor.bytes(),
            .caret = chat.editor.scalarOffset(chat.editor.caret).?,
            .selection = if (chat.editor.selection()) |selection| .{
                .start = chat.editor.scalarOffset(selection.start).?,
                .end = chat.editor.scalarOffset(selection.end).?,
            } else null,
            .editable = true,
        },
        .bounds = accessibleBounds(g.input),
        .state = .{ .focusable = true, .focused = window.focused and chat.focus == .input },
    });
    const can_send = std.mem.trim(u8, chat.editor.bytes(), " \t").len != 0;
    try items.append(a, .{
        .id = "send",
        .role = .button,
        .action = true,
        .name = "Send",
        .bounds = accessibleBounds(g.send),
        .state = .{ .enabled = can_send, .sensitive = can_send, .focusable = true, .focused = window.focused and chat.focus == .send },
    });
    if (g.side > 0 and g.h >= 380) {
        try items.append(a, .{
            .id = "follow",
            .role = .check_box,
            .action = true,
            .name = "Follow latest",
            .bounds = accessibleBounds(g.follow),
            .state = .{ .focusable = true, .focused = window.focused and chat.focus == .follow, .checked = chat.follow.checked },
        });
        try items.append(a, .{
            .id = "zoom",
            .role = .slider,
            .name = "Text size",
            .value = .{ .minimum = chat.scale.min, .maximum = chat.scale.max, .current = chat.scale.value, .step = 1 },
            .bounds = accessibleBounds(g.scale),
            .state = .{ .focusable = true, .focused = window.focused and chat.focus == .scale },
        });
    }
    try bridge.setItems(items.items);
}

fn applyAccessibleRequest(chat: *Chat, window: *platform.Window, geometry: Geometry, request: accessibility.Request) !bool {
    const show_sidebar = geometry.side > 0 and geometry.h >= 380;
    if (request == .focus) {
        const id = request.focus;
        chat.focus = if (std.mem.eql(u8, id, "composer")) .input else if (std.mem.eql(u8, id, "send") and std.mem.trim(u8, chat.editor.bytes(), " \t").len != 0) .send else if (show_sidebar and std.mem.eql(u8, id, "follow")) .follow else if (show_sidebar and std.mem.eql(u8, id, "zoom")) .scale else return false;
        window.requestFocus();
        return true;
    }
    if (request == .set_value) {
        const next = request.set_value;
        if (!show_sidebar or !std.mem.eql(u8, next.id, "zoom")) return false;
        chat.scale.setValue(@floatCast(next.value));
        return true;
    }
    if (request == .activate) {
        if (std.mem.eql(u8, request.activate, "send")) {
            if (std.mem.trim(u8, chat.editor.bytes(), " \t").len == 0) return false;
            try activate(chat, geometry, .send);
            return true;
        }
        if (std.mem.eql(u8, request.activate, "follow") and show_sidebar) {
            try activate(chat, geometry, .follow);
            return true;
        }
        return false;
    }

    const id = switch (request) {
        .activate, .focus, .set_value => unreachable,
        inline else => |edit_request| edit_request.id,
    };
    if (!std.mem.eql(u8, id, "composer")) return false;
    return switch (request) {
        .activate, .focus, .set_value => unreachable,
        .set_text => |edit_request| replaceDraft(chat, 0, chat.editor.scalarOffset(chat.editor.bytes().len).?, edit_request.text),
        .insert_text => |edit_request| replaceDraft(chat, edit_request.offset, edit_request.offset, edit_request.text),
        .delete_text => |range| replaceDraft(chat, range.start, range.end, ""),
        .set_caret => |caret| selectDraft(chat, caret.offset, caret.offset),
        .set_selection => |range| selectDraft(chat, range.start, range.end),
        .add_selection => |range| selectDraft(chat, range.start, range.end),
        .remove_selection => blk: {
            const caret = chat.editor.scalarOffset(chat.editor.caret).?;
            break :blk selectDraft(chat, caret, caret);
        },
    };
}

fn isDraftText(bytes: []const u8) bool {
    for (bytes) |byte| if (byte < 0x20 or byte == 0x7f) return false;
    return std.unicode.utf8ValidateSlice(bytes);
}

fn insertDraft(chat: *Chat, bytes: []const u8) !void {
    if (!isDraftText(bytes)) return;
    const replaced = if (chat.editor.selection()) |selection| selection.end - selection.start else 0;
    if (bytes.len <= draft_limit - (chat.editor.bytes().len - replaced)) try chat.editor.insert(bytes);
}

fn replaceDraft(chat: *Chat, first: usize, last: usize, bytes: []const u8) !bool {
    if (first > last or !isDraftText(bytes)) return false;
    const a = chat.editor.byteOffset(first) orelse return false;
    const b = chat.editor.byteOffset(last) orelse return false;
    if (bytes.len > draft_limit - (chat.editor.bytes().len - (b - a))) return false;
    try chat.editor.replace(a, b, bytes);
    chat.focus = .input;
    return true;
}

fn selectDraft(chat: *Chat, first: usize, last: usize) bool {
    const a = chat.editor.byteOffset(first) orelse return false;
    const b = chat.editor.byteOffset(last) orelse return false;
    chat.editor.setSelection(a, b);
    chat.focus = .input;
    return true;
}

fn activate(chat: *Chat, g: Geometry, target: Keys) !void {
    switch (target) {
        .input, .send => try chat.send(g.log.h),
        .follow => {
            if (chat.follow.toggle()) chat.scroll.end(chat.content(), g.log.h);
        },
        .scale => {},
    }
}

fn caretFromPointer(chat: *Chat, face: *Face, g: Geometry, point: Point, extend: bool) !void {
    const x = point.x - g.editorClip().x + chat.x_offset;
    chat.editor.setCaret(try face.font.hitTest(chat.editor.bytes(), 15, x, 0), extend);
}

fn setScale(chat: *Chat, g: Geometry, x: f32) void {
    chat.scale.setFromPosition(x, g.scale.x, g.scale.w);
}

fn thumb(g: Geometry, chat: *const Chat) ?Rect {
    if (g.log.h <= 0 or g.rail.h <= 24 or chat.content() <= g.log.h) return null;
    const height = @min(g.rail.h, @max(24, g.rail.h * (g.log.h / chat.content())));
    const pct = chat.scroll.offset / (chat.content() - g.log.h);
    return .{ .x = g.rail.x, .y = g.rail.y + (g.rail.h - height) * pct, .w = g.rail.w, .h = height };
}

fn dragScroll(chat: *Chat, g: Geometry, y: f32) void {
    const scrollbar = thumb(g, chat) orelse return;
    const travel = g.rail.h - scrollbar.h;
    if (travel <= 0) return;
    const fraction = std.math.clamp((y - g.rail.y - scrollbar.h / 2) / travel, 0, 1);
    chat.scroll.offset = (chat.content() - g.log.h) * fraction;
}

fn panel(r: *render.Renderer, rect: Rect, fill: Color, radius: f32, clip: ?Rect) !void {
    try r.rect(rect, .{ .fill = fill, .radius = radius }, clip);
}

fn rule(r: *render.Renderer, x: f32, y: f32, w: f32, c: Color) !void {
    try panel(r, .{ .x = x, .y = y, .w = w, .h = 1 }, c, 0, null);
}

fn contains(rect: Rect, point: Point) bool {
    return point.x >= rect.x and point.x < rect.x + rect.w and point.y >= rect.y and point.y < rect.y + rect.h;
}

fn intersection(a: Rect, b: Rect) Rect {
    const x = @max(a.x, b.x);
    const y = @max(a.y, b.y);
    return .{ .x = x, .y = y, .w = @max(0, @min(a.x + a.w, b.x + b.w) - x), .h = @max(0, @min(a.y + a.h, b.y + b.h) - y) };
}

fn number(value: usize) f32 {
    return @floatFromInt(value);
}
