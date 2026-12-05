const std = @import("std");
const justui = @import("justui");
const markup = justui.markup;
const Color = justui.render.Color;

const State = struct {
    reviewed: bool = false,

    fn readReviewStatus(self: *const State) markup.Value {
        return .{ .text = if (self.reviewed) "All caught up. Your weekly digest is reviewed." else "Three updates are ready for your review." };
    }

    fn readReviewAction(self: *const State) markup.Value {
        return .{ .text = if (self.reviewed) "Reviewed ✓" else "Mark as reviewed" };
    }

    fn toggleReview(self: *State) void {
        self.reviewed = !self.reviewed;
    }

    const bindings: markup.Bindings(State) = .{
        .text = &.{
            .{ .name = "review_status", .read = readReviewStatus },
            .{ .name = "review_action", .read = readReviewAction },
        },
        .actions = &.{.{ .name = "toggle_review", .call = toggleReview }},
    };
};

const options = @import("markup_options");

pub fn main() u8 {
    var state: State = .{};
    return justui.markup_app.run(State, "Dashboard.jui", if (options.compiled) @embedFile("Dashboard.jui") else null, State.bindings, &state, .{
        .window = .{ .title = "justui / Dashboard", .width = 760, .height = 500 },
        .clear = Color.rgb(0x0b1220),
        .focus_color = Color.rgb(0x9ee9d1),
    }) catch |err| {
        std.debug.print("dashboard: {s}\n", .{@errorName(err)});
        return 1;
    };
}
