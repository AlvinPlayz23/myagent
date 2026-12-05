const std = @import("std");
const markup = @import("markup.zig");

const Allocator = std.mem.Allocator;

pub const max_file_bytes = 1024 * 1024;

pub const PollResult = enum {
    unchanged,
    reloaded,
    rejected,
};

pub const Diagnostic = struct {
    file: []const u8,
    span: markup.Span,
    line: usize,
    column: usize,
    message: []const u8,
    is_read_error: bool = false,

    pub fn format(self: Diagnostic, allocator: Allocator) ![]u8 {
        if (self.is_read_error) {
            return std.fmt.allocPrint(allocator, "{s}:{d}:{d}: cannot read markup: {s}", .{
                self.file,
                self.line,
                self.column,
                self.message,
            });
        }
        return std.fmt.allocPrint(allocator, "{s}:{d}:{d}: {s}", .{
            self.file,
            self.line,
            self.column,
            self.message,
        });
    }
};

/// Polls one file and swaps programs only after a complete parse succeeds.
/// Bindings are retained for future reloads; their slices must outlive this value.
pub fn Live(comptime State: type) type {
    const B = markup.Bindings(State);
    const P = markup.Program(State);

    return struct {
        const Self = @This();

        allocator: Allocator,
        path: []u8,
        bindings: B,
        current: ?P = null,
        observed: []u8 = &.{},
        has_observed: bool = false,
        last_read_error: ?anyerror = null,
        content_diagnostic: ?Diagnostic = null,
        last_diagnostic: ?Diagnostic = null,

        /// The first poll happens during initialization. Invalid or missing files
        /// are reported through `last_diagnostic` and may be fixed on later polls.
        pub fn init(allocator: Allocator, path: []const u8, bindings: B) !Self {
            var self = Self{
                .allocator = allocator,
                .path = try allocator.dupe(u8, path),
                .bindings = bindings,
            };
            errdefer self.deinit();
            _ = try self.poll();
            return self;
        }

        pub fn deinit(self: *Self) void {
            if (self.current) |*current_program| current_program.deinit();
            if (self.has_observed) self.allocator.free(self.observed);
            self.allocator.free(self.path);
            self.* = undefined;
        }

        /// Returns null until the file has produced its first valid program.
        /// The pointer stays valid until a poll returns `reloaded` or this value is deinitialized.
        /// Built text belongs to `markup.Frame`, so a program swap does not invalidate it.
        pub fn program(self: *const Self) ?*const P {
            if (self.current) |*current| return current;
            return null;
        }

        /// Hash of the most recently observed file contents, including rejected edits.
        pub fn contentHash(self: *const Self) ?u64 {
            if (!self.has_observed) return null;
            return std.hash.Wyhash.hash(0, self.observed);
        }

        /// Reads the path each call, so in-place writes and atomic renames are both seen.
        /// Identical contents are compared directly and never reparsed.
        pub fn poll(self: *Self) !PollResult {
            const source = std.fs.cwd().readFileAlloc(self.allocator, self.path, max_file_bytes + 1) catch |err| {
                if (self.last_read_error != null and self.last_read_error.? == err) return .unchanged;
                self.last_read_error = err;
                if (err == error.FileTooBig) {
                    const problem = Diagnostic{
                        .file = self.path,
                        .span = .{ .start = max_file_bytes, .end = max_file_bytes + 1 },
                        .line = 1,
                        .column = 1,
                        .message = "markup exceeds the 1 MiB limit",
                    };
                    self.last_diagnostic = problem;
                } else {
                    self.last_diagnostic = .{
                        .file = self.path,
                        .span = .{ .start = 0, .end = 0 },
                        .line = 1,
                        .column = 1,
                        .message = @errorName(err),
                        .is_read_error = true,
                    };
                }
                return .rejected;
            };
            defer self.allocator.free(source);
            self.last_read_error = null;

            if (self.has_observed and std.mem.eql(u8, source, self.observed)) {
                self.last_diagnostic = self.content_diagnostic;
                return .unchanged;
            }

            if (source.len > max_file_bytes) {
                const observed = try self.allocator.dupe(u8, source);
                self.replaceObserved(observed);
                const point = markup.position(source, max_file_bytes);
                const problem = Diagnostic{
                    .file = self.path,
                    .span = .{ .start = max_file_bytes, .end = max_file_bytes + 1 },
                    .line = point.line,
                    .column = point.column,
                    .message = "markup exceeds the 1 MiB limit",
                };
                self.content_diagnostic = problem;
                self.last_diagnostic = problem;
                return .rejected;
            }

            const observed = try self.allocator.dupe(u8, source);
            errdefer self.allocator.free(observed);
            var parse_diagnostic: ?markup.Diagnostic = null;
            var next = P.init(self.allocator, source, self.bindings, &parse_diagnostic) catch |err| {
                if (parse_diagnostic) |problem| {
                    self.replaceObserved(observed);
                    const point = markup.position(source, problem.span.start);
                    const diagnostic = Diagnostic{
                        .file = self.path,
                        .span = problem.span,
                        .line = point.line,
                        .column = point.column,
                        .message = problem.message,
                    };
                    self.content_diagnostic = diagnostic;
                    self.last_diagnostic = diagnostic;
                    return .rejected;
                }
                return err;
            };
            errdefer next.deinit();

            self.replaceObserved(observed);
            if (self.current) |*current| current.deinit();
            self.current = next;
            self.content_diagnostic = null;
            self.last_diagnostic = null;
            return .reloaded;
        }

        fn replaceObserved(self: *Self, observed: []u8) void {
            if (self.has_observed) self.allocator.free(self.observed);
            self.observed = observed;
            self.has_observed = true;
        }
    };
}

test "live reload accepts in-place edits and atomic replacement, rejects then recovers" {
    const testing = std.testing;
    const State = struct {};
    var temp = testing.tmpDir(.{});
    defer temp.cleanup();
    const directory = try temp.dir.realpathAlloc(testing.allocator, ".");
    defer testing.allocator.free(directory);
    const path = try std.fs.path.join(testing.allocator, &.{ directory, "view.jui" });
    defer testing.allocator.free(path);

    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = "<div><p>initial</p></div>" });
    var live = try Live(State).init(testing.allocator, path, .{});
    defer live.deinit();
    try testing.expect(live.program() != null);
    try testing.expectEqual(PollResult.unchanged, try live.poll());

    const initial_hash = live.contentHash().?;
    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = "<div><p>updated</p></div>" });
    try testing.expectEqual(PollResult.reloaded, try live.poll());
    try testing.expect(live.contentHash().? != initial_hash);

    try temp.dir.writeFile(.{ .sub_path = "replacement.jui", .data = "<div><p>atomic replacement</p></div>" });
    try temp.dir.rename("replacement.jui", "view.jui");
    try testing.expectEqual(PollResult.reloaded, try live.poll());
    const good_hash = live.contentHash().?;
    const good_program = live.program().?;

    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = "<div>\n  <p>bad</span>\n</div>" });
    try testing.expectEqual(PollResult.rejected, try live.poll());
    try testing.expect(good_hash != live.contentHash().?);
    try testing.expectEqual(good_program, live.program().?);
    const problem = live.last_diagnostic.?;
    try testing.expectEqual(@as(usize, 2), problem.line);
    const formatted = try problem.format(testing.allocator);
    defer testing.allocator.free(formatted);
    try testing.expect(std.mem.startsWith(u8, formatted, path));
    try testing.expect(std.mem.indexOf(u8, formatted, ":2:") != null);
    try testing.expectEqual(PollResult.unchanged, try live.poll());

    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = "<div><p>recovered</p></div>" });
    try testing.expectEqual(PollResult.reloaded, try live.poll());
    try testing.expect(live.last_diagnostic == null);
}

test "live reports an initially invalid file and recovers when it becomes valid" {
    const testing = std.testing;
    const State = struct {};
    var temp = testing.tmpDir(.{});
    defer temp.cleanup();
    const directory = try temp.dir.realpathAlloc(testing.allocator, ".");
    defer testing.allocator.free(directory);
    const path = try std.fs.path.join(testing.allocator, &.{ directory, "view.jui" });
    defer testing.allocator.free(path);

    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = "<div>" });
    var live = try Live(State).init(testing.allocator, path, .{});
    defer live.deinit();
    try testing.expect(live.program() == null);
    try testing.expect(live.last_diagnostic != null);
    try testing.expectEqual(PollResult.unchanged, try live.poll());

    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = "<div><p>ready</p></div>" });
    try testing.expectEqual(PollResult.reloaded, try live.poll());
    try testing.expect(live.program() != null);
}

test "live rejects files above the size cap" {
    const testing = std.testing;
    const State = struct {};
    var temp = testing.tmpDir(.{});
    defer temp.cleanup();
    const directory = try temp.dir.realpathAlloc(testing.allocator, ".");
    defer testing.allocator.free(directory);
    const path = try std.fs.path.join(testing.allocator, &.{ directory, "view.jui" });
    defer testing.allocator.free(path);

    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = "<div><p>ready</p></div>" });
    var live = try Live(State).init(testing.allocator, path, .{});
    defer live.deinit();

    const large = try testing.allocator.alloc(u8, max_file_bytes + 2);
    defer testing.allocator.free(large);
    @memset(large, 'x');
    try temp.dir.writeFile(.{ .sub_path = "view.jui", .data = large });
    try testing.expectEqual(PollResult.rejected, try live.poll());
    try testing.expectEqualStrings("markup exceeds the 1 MiB limit", live.last_diagnostic.?.message);
    try testing.expectEqual(PollResult.unchanged, try live.poll());
}
