const std = @import("std");
const justui = @import("justui");
const ui = justui.ui;
const Color = justui.render.Color;

const State = struct { count: i64 = 0, number: [24]u8 = undefined };
const Action = enum(ui.SemanticId) { decrement = 1, increment, reset };

const ink = Color.rgb(0xe9f2fb);
const muted = Color.rgb(0xa2b7cc);
const mint = Color.rgb(0x70e3c0);
const border = Color.rgb(0x395169);

pub fn main() !void {
    const allocator = std.heap.page_allocator;
    const font_override = std.posix.getenv("JUSTUI_FONT");
    var options: justui.app.Options = .{
        .window = .{ .title = "justui / Counter", .width = 680, .height = 470 },
        .clear = Color.rgb(0x0d1725),
        .focus_color = Color.rgb(0xfccf83),
    };
    if (font_override) |path| options.font_path = path;
    var state: State = .{};
    try justui.app.run(State, allocator, options, &state, build, act);
}

fn build(state: *State, view: *ui.View) !void {
    const root = try view.add(null, .{
        .layout = .{
            .direction = .column,
            .align_items = .center,
            .justify_content = .center,
            .padding = .{ .top = 16, .bottom = 16, .left = 16, .right = 16 },
        },
    });
    const column = try view.add(root.index, .{
        .layout = .{
            .direction = .column,
            .width = .{ .percent = 1 },
            .max_width = .{ .px = 460 },
            .gap = 16,
        },
    });
    _ = (try view.label(column.index, "JUSTUI   /   NATIVE DEMO")).textStyle(13, mint);

    const card = (try view.add(column.index, .{
        .paint = .{
            .fill = Color.rgb(0x172638),
            .radius = 24,
            .border_width = 1,
            .border_color = border,
            .shadow = .{ .color = Color.rgba(0x000000, 0.65), .blur = 18, .offset_y = 9 },
        },
    })).column().padding(24).gap(16);

    _ = (try view.label(card.index, "Counter")).textStyle(25, ink);
    _ = (try view.label(card.index, "State in Zig. Pixels in OpenGL.")).textStyle(14, muted);

    const value = try std.fmt.bufPrint(&state.number, "{d}", .{state.count});
    _ = try view.add(card.index, .{
        .kind = .label,
        .text = value,
        .font_size = 58,
        .text_color = ink,
        .text_align = .center,
        .paint = .{ .fill = Color.rgb(0x101d2e), .radius = 15 },
        .layout = .{ .height = .{ .px = 100 } },
    });

    const row = (try view.div(card.index, null)).row().gap(12);
    _ = (try view.button(row.index, @intFromEnum(Action.decrement), "−  Decrease"))
        .width(.{ .px = 0 }).grow(1).height(.{ .px = 44 }).radius(10)
        .fill(Color.rgb(0x253a50)).border(1, border).textStyle(14, ink);
    _ = (try view.button(row.index, @intFromEnum(Action.increment), "+  Increase"))
        .width(.{ .px = 0 }).grow(1).height(.{ .px = 44 }).radius(10)
        .fill(mint).textStyle(14, Color.rgb(0x102b28));
    _ = (try view.button(row.index, @intFromEnum(Action.reset), "Reset"))
        .width(.{ .px = 78 }).height(.{ .px = 44 }).radius(10)
        .fill(Color.rgb(0x253a50)).border(1, border).disabled(state.count == 0).textStyle(14, ink);

    _ = try view.add(column.index, .{
        .kind = .label,
        .text = "TAB TO FOCUS  /  ENTER TO ACTIVATE  /  ESC TO CLOSE",
        .font_size = 11,
        .text_color = muted,
        .text_align = .center,
    });
}

fn act(state: *State, id: ui.SemanticId) void {
    switch (std.enums.fromInt(Action, id) orelse return) {
        .increment => state.count +|= 1,
        .decrement => state.count -|= 1,
        .reset => state.count = 0,
    }
}
