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

const Context = struct {
    state: State = .{},
    program: markup.Program(State),
    frame: markup.Frame,

    fn build(self: *Context, view: *justui.ui.View) !void {
        try self.program.build(&self.frame, view, &self.state);
    }

    fn activate(self: *Context, action: justui.ui.SemanticId) void {
        self.program.dispatch(&self.state, action);
    }
};

pub fn main() u8 {
    return run() catch |err| {
        std.debug.print("dashboard: {s}\n", .{@errorName(err)});
        return 1;
    };
}

fn run() !u8 {
    const allocator = std.heap.page_allocator;
    var args = std.process.args();
    _ = args.next();
    const requested = args.next();
    if (args.next() != null) {
        std.debug.print("usage: dashboard [path/to/Dashboard.jui]\n", .{});
        return 1;
    }
    const default_path = if (requested == null) try defaultMarkupPath(allocator) else null;
    defer if (default_path) |path| allocator.free(path);
    const path: []const u8 = if (requested) |file| file else default_path.?;
    var ctx: Context = .{
        .program = (try load(allocator, path)) orelse return 1,
        .frame = markup.Frame.init(allocator),
    };
    defer ctx.program.deinit();
    defer ctx.frame.deinit();

    var options: justui.app.Options = .{
        .window = .{ .title = "justui / Dashboard", .width = 760, .height = 500 },
        .clear = Color.rgb(0x0b1220),
        .focus_color = Color.rgb(0x9ee9d1),
    };
    if (std.posix.getenv("JUSTUI_FONT")) |font| options.font_path = font;
    try justui.app.run(Context, allocator, options, &ctx, Context.build, Context.activate);
    return 0;
}

fn defaultMarkupPath(allocator: std.mem.Allocator) ![]u8 {
    const dir = try std.fs.selfExeDirPathAlloc(allocator);
    defer allocator.free(dir);
    return std.fs.path.join(allocator, &.{ dir, "Dashboard.jui" });
}

fn load(allocator: std.mem.Allocator, path: []const u8) !?markup.Program(State) {
    const source = std.fs.cwd().readFileAlloc(allocator, path, 1024 * 1024) catch |err| {
        std.debug.print("{s}: cannot read markup: {s}\n", .{ path, @errorName(err) });
        return null;
    };
    defer allocator.free(source);
    var diagnostic: ?markup.Diagnostic = null;
    return markup.Program(State).init(allocator, source, State.bindings, &diagnostic) catch |err| {
        if (diagnostic) |problem| {
            const point = markup.position(source, problem.span.start);
            std.debug.print("{s}:{d}:{d}: {s}\n", .{ path, point.line, point.column, problem.message });
            return null;
        }
        return err;
    };
}
