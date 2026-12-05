const std = @import("std");
const ui = @import("../view.zig");
const app = @import("../app.zig");
const markup = @import("markup.zig");
const dev = @import("live.zig");

/// Launches the same Zig application from either watched markup or static tables.
pub fn run(
    comptime State: type,
    comptime file: []const u8,
    comptime embedded: ?[]const u8,
    comptime bindings: markup.Bindings(State),
    state: *State,
    options: app.Options,
) !u8 {
    const allocator = std.heap.page_allocator;
    var args = std.process.args();
    _ = args.next();
    var opts = options;
    if (std.posix.getenv("JUSTUI_FONT")) |font| opts.font_path = font;
    if (std.posix.getenv("JUSTUI_ACCESSIBILITY")) |value| opts.accessibility_preview = std.mem.eql(u8, value, "1");

    const Program = markup.Program(State);
    const Live = dev.Live(State);
    const Context = struct {
        state: *State,
        frame: markup.Frame,
        source: if (embedded == null) Live else Program,

        fn program(self: *@This()) *const Program {
            return if (embedded == null) self.source.program().? else &self.source;
        }

        fn build(self: *@This(), view: *ui.View) !void {
            try self.program().build(&self.frame, view, self.state);
        }

        fn action(self: *@This(), id: ui.SemanticId) void {
            self.program().dispatch(self.state, id);
        }

        fn update(self: *@This()) !bool {
            return switch (try self.source.poll()) {
                .unchanged => false,
                .reloaded => true,
                .rejected => blk: {
                    try show(self.source.last_diagnostic, allocator);
                    break :blk false;
                },
            };
        }
    };

    const initial = if (embedded) |source| blk: {
        if (args.next() != null) {
            std.debug.print("compiled markup does not accept a file argument\n", .{});
            return 1;
        }
        break :blk comptime Program.initComptime(file, source, bindings);
    } else blk: {
        const requested = args.next();
        if (args.next() != null) {
            std.debug.print("expected at most one markup path\n", .{});
            return 1;
        }
        const default = if (requested == null) try companionPath(allocator, file) else null;
        defer if (default) |path| allocator.free(path);
        const path: []const u8 = if (requested) |given| given else default.?;
        var live = try Live.init(allocator, path, bindings);
        if (live.program() == null) {
            defer live.deinit();
            try show(live.last_diagnostic, allocator);
            return 1;
        }
        break :blk live;
    };
    var context: Context = .{ .state = state, .frame = markup.Frame.init(allocator), .source = initial };
    defer context.frame.deinit();
    defer context.source.deinit();
    try app.runWithUpdates(Context, allocator, opts, &context, Context.build, Context.action, if (embedded == null) Context.update else null);
    return 0;
}

fn companionPath(allocator: std.mem.Allocator, file: []const u8) ![]u8 {
    const dir = try std.fs.selfExeDirPathAlloc(allocator);
    defer allocator.free(dir);
    return std.fs.path.join(allocator, &.{ dir, file });
}

fn show(problem: ?dev.Diagnostic, allocator: std.mem.Allocator) !void {
    if (problem) |diagnostic| {
        const message = try diagnostic.format(allocator);
        defer allocator.free(message);
        std.debug.print("{s}\n", .{message});
    }
}
