const std = @import("std");
const justui = @import("justui");
const markup = justui.markup;
const Color = justui.render.Color;

const State = struct {
    count: i64 = 0,

    fn readCount(self: *const State) markup.Value {
        return .{ .signed = self.count };
    }

    fn isZero(self: *const State) bool {
        return self.count == 0;
    }

    fn decrement(self: *State) void {
        self.count -|= 1;
    }

    fn increment(self: *State) void {
        self.count +|= 1;
    }

    fn reset(self: *State) void {
        self.count = 0;
    }

    const bindings: markup.Bindings(State) = .{
        .text = &.{.{ .name = "count", .read = readCount }},
        .flags = &.{.{ .name = "is_zero", .read = isZero }},
        .actions = &.{
            .{ .name = "decrement", .call = decrement },
            .{ .name = "increment", .call = increment },
            .{ .name = "reset", .call = reset },
        },
    };
};

const options = @import("markup_options");

pub fn main() u8 {
    var state: State = .{};
    return justui.markup_app.run(State, "Counter.jui", if (options.compiled) @embedFile("Counter.jui") else null, State.bindings, &state, .{
        .window = .{ .title = "justui / Counter", .width = 680, .height = 470 },
        .clear = Color.rgb(0x0d1725),
        .focus_color = Color.rgb(0xfccf83),
    }) catch |err| {
        std.debug.print("counter: {s}\n", .{@errorName(err)});
        return 1;
    };
}
