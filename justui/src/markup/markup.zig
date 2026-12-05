const std = @import("std");
const ui = @import("../view.zig");
const syntax = @import("parse.zig");
const source_position = @import("../source.zig");
const style = @import("../style/style.zig");

pub const Span = syntax.Span;
pub const Diagnostic = syntax.Diagnostic;
pub const Document = syntax.Document;
pub const parse = syntax.parse;

pub const Position = source_position.Position;
pub const position = source_position.position;

pub const Value = union(enum) {
    text: []const u8,
    signed: i64,
    unsigned: u64,
};

/// Text and flags borrow the current state; actions mutate it. Strings returned
/// by text bindings are copied into the frame, never parsed as markup.
pub fn Bindings(comptime State: type) type {
    return struct {
        pub const Text = *const fn (*const State) Value;
        pub const Flag = *const fn (*const State) bool;
        pub const Action = *const fn (*State) void;

        text: []const struct { name: []const u8, read: Text } = &.{},
        flags: []const struct { name: []const u8, read: Flag } = &.{},
        actions: []const struct { name: []const u8, call: Action } = &.{},
        theme: style.Theme = style.default_theme,
    };
}

/// Owns strings emitted for the current view. Keep it alive until that view
/// has been cleared and rebuild the view before reusing it.
pub const Frame = struct {
    arena: std.heap.ArenaAllocator,

    pub fn init(allocator: std.mem.Allocator) Frame {
        return .{ .arena = std.heap.ArenaAllocator.init(allocator) };
    }

    pub fn deinit(self: *Frame) void {
        self.arena.deinit();
    }
};

/// Prepares a runtime document once, resolving class tokens and named Zig
/// bindings before the application opens a window.
pub fn Program(comptime State: type) type {
    const B = Bindings(State);
    return struct {
        const Self = @This();
        const Part = union(enum) { literal: Span, binding: B.Text };
        const Element = struct {
            options: ui.Options,
            parent: ?usize,
            part_start: usize,
            part_count: usize,
            click: ?B.Action,
            disabled: ?B.Flag,
        };

        arena: ?std.heap.ArenaAllocator,
        elements: []const Element,
        parts: []const Part,
        literals: []const u8,

        /// The prepared program owns its source data and does not borrow the bindings table.
        pub fn init(allocator: std.mem.Allocator, source: []const u8, bindings: B, diagnostic: *?Diagnostic) !Self {
            var arena = std.heap.ArenaAllocator.init(allocator);
            errdefer arena.deinit();
            diagnostic.* = null;
            const a = arena.allocator();
            var parsed = try parse(a, source, diagnostic);
            defer parsed.deinit();
            const prepared = try prepare(a, parsed.elements, try a.alloc(Element, parsed.elements.len), .empty, .empty, source, bindings, diagnostic);
            return .{ .arena = arena, .elements = prepared.elements, .parts = prepared.parts, .literals = prepared.literals };
        }

        pub fn initComptime(comptime path: []const u8, comptime source: []const u8, comptime bindings: B) Self {
            const baked = comptime blk: {
                @setEvalBranchQuota(2_000_000 + source.len * 1_000);
                if (source.len > 1024 * 1024) @compileError(path ++ ": markup exceeds 1 MiB");
                const tag_bound = std.mem.count(u8, source, "<");
                const part_bound = tag_bound + 2 * std.mem.count(u8, source, "{");
                var parse_elements: [tag_bound]syntax.Element = undefined;
                var parse_parts: [part_bound]syntax.Part = undefined;
                var diagnostic: ?Diagnostic = null;

                const parsed = syntax.parseInto(source, &diagnostic, &parse_elements, &parse_parts) catch |err|
                    compileDiagnostic(path, source, diagnostic, err);
                var elements: [parsed.len]Element = undefined;
                var parts: [parse_parts.len]Part = undefined;
                var literals: [source.len]u8 = undefined;
                const prepared = prepare(undefined, parsed, &elements, .initBuffer(&parts), .initBuffer(&literals), source, bindings, &diagnostic) catch |err|
                    compileDiagnostic(path, source, diagnostic, err);
                const element_count: usize = prepared.elements.len;
                const part_count: usize = prepared.parts.len;
                const literal_count: usize = prepared.literals.len;
                const Tables = struct {
                    elements: [element_count]Element,
                    parts: [part_count]Part,
                    literals: [literal_count]u8,
                };
                var frozen: Tables = undefined;
                @memcpy(&frozen.elements, prepared.elements);
                @memcpy(&frozen.parts, prepared.parts);
                @memcpy(&frozen.literals, prepared.literals);
                break :blk frozen;
            };
            return .{ .arena = null, .elements = &baked.elements, .parts = &baked.parts, .literals = &baked.literals };
        }

        const Prepared = struct { elements: []const Element, parts: []const Part, literals: []const u8 };

        fn prepare(
            a: std.mem.Allocator,
            parsed: []const syntax.Element,
            elements: []Element,
            parts_storage: std.ArrayList(Part),
            literal_storage: std.ArrayList(u8),
            owned: []const u8,
            bindings: B,
            diagnostic: *?Diagnostic,
        ) !Prepared {
            var flat_parts = parts_storage;
            var literals = literal_storage;
            var ids: std.AutoHashMapUnmanaged(ui.SemanticId, void) = .empty;
            defer if (!@inComptime()) ids.deinit(a);
            for (parsed, elements, 0..) |node, *out, index| {
                var options: ui.Options = .{ .kind = switch (node.tag) {
                    .div => .div,
                    .p, .span => .label,
                    .button => .button,
                } };
                if (node.class) |span| {
                    var problem: ?style.Diagnostic = null;
                    options = style.resolve(slice(owned, span), bindings.theme, options, &problem) catch {
                        const err = problem.?;
                        return invalid(diagnostic, .{ .start = span.start + err.start, .end = span.start + err.end }, err.message);
                    };
                }
                if (node.id) |span| {
                    const id = slice(owned, span);
                    if (!validId(id)) return invalid(diagnostic, span, "id must contain only letters, digits, underscores, or hyphens");
                    const key = std.hash.Wyhash.hash(0, id);
                    const duplicate = if (@inComptime()) blk: {
                        for (elements[0..index]) |previous| {
                            if (previous.options.semantic_id == key) break :blk true;
                        }
                        break :blk false;
                    } else (try ids.getOrPut(a, key)).found_existing;
                    if (duplicate) return invalid(diagnostic, span, "duplicate element id");
                    options.semantic_id = key;
                } else if (node.tag == .button) {
                    return invalid(diagnostic, node.span, "button requires an id");
                }
                const click: ?B.Action = if (node.click) |span|
                    findNamed(bindings.actions, slice(owned, span), "call") orelse
                        return invalid(diagnostic, span, "unknown action binding")
                else if (node.tag == .button)
                    return invalid(diagnostic, node.span, "button requires an on:click binding")
                else
                    null;
                const disabled: ?B.Flag = if (node.disabled) |span|
                    findNamed(bindings.flags, slice(owned, span), "read") orelse
                        return invalid(diagnostic, span, "unknown flag binding")
                else
                    null;
                if (click != null) options.action_id = @intCast(index + 1);
                const start = flat_parts.items.len;
                for (node.parts) |part| {
                    const resolved: Part = switch (part) {
                        .literal => |span| blk: {
                            const literal_start = literals.items.len;
                            const bytes = slice(owned, span);
                            if (@inComptime()) try literals.appendSliceBounded(bytes) else try literals.appendSlice(a, bytes);
                            break :blk .{ .literal = .{ .start = literal_start, .end = literals.items.len } };
                        },
                        .binding => |span| .{ .binding = findNamed(bindings.text, slice(owned, span), "read") orelse
                            return invalid(diagnostic, span, "unknown text binding") },
                    };
                    if (@inComptime()) try flat_parts.appendBounded(resolved) else try flat_parts.append(a, resolved);
                }
                out.* = .{
                    .parent = node.parent,
                    .options = options,
                    .part_start = start,
                    .part_count = node.parts.len,
                    .click = click,
                    .disabled = disabled,
                };
            }
            return .{
                .elements = elements,
                .parts = if (@inComptime()) flat_parts.items else try flat_parts.toOwnedSlice(a),
                .literals = if (@inComptime()) literals.items else try literals.toOwnedSlice(a),
            };
        }

        pub fn deinit(self: *Self) void {
            if (self.arena) |*arena| arena.deinit();
        }

        /// Call after clearing the view; element indices are local to this document.
        pub fn build(self: *const Self, frame: *Frame, view: *ui.View, state: *const State) !void {
            if (view.getNodes().len != 0) return error.ExpectedEmptyView;
            _ = frame.arena.reset(.retain_capacity);
            const allocator = frame.arena.allocator();
            for (self.elements) |element| {
                var options = element.options;
                if (element.disabled) |read| options.disabled = read(state);
                options.text = try compose(allocator, self.parts[element.part_start..][0..element.part_count], self.literals, state);
                _ = try view.add(element.parent, options);
            }
        }

        pub fn dispatch(self: *const Self, state: *State, action: ui.SemanticId) void {
            if (action == 0 or action > self.elements.len) return;
            const element = self.elements[@intCast(action - 1)];
            if (element.disabled) |read| if (read(state)) return;
            if (element.click) |call| call(state);
        }
    };
}

fn compileDiagnostic(comptime path: []const u8, comptime source: []const u8, comptime diagnostic: ?Diagnostic, comptime err: anyerror) noreturn {
    if (diagnostic) |problem| {
        const point = position(source, problem.span.start);
        @compileError(std.fmt.comptimePrint("{s}:{d}:{d}: {s}", .{ path, point.line, point.column, problem.message }));
    }
    @compileError(path ++ ": cannot compile markup: " ++ @errorName(err));
}

fn compose(allocator: std.mem.Allocator, parts: anytype, literals: []const u8, state: anytype) ![]const u8 {
    var text: std.ArrayList(u8) = .empty;
    var space = false;
    for (parts) |part| switch (part) {
        .literal => |literal| for (slice(literals, literal)) |byte| {
            if (std.ascii.isWhitespace(byte)) {
                space = text.items.len != 0;
            } else {
                if (space) try text.append(allocator, ' ');
                space = false;
                try text.append(allocator, byte);
            }
        },
        .binding => |read| {
            var number: [20]u8 = undefined;
            const value = switch (read(state)) {
                .text => |bytes| bytes,
                .signed => |n| std.fmt.bufPrint(&number, "{d}", .{n}) catch unreachable,
                .unsigned => |n| std.fmt.bufPrint(&number, "{d}", .{n}) catch unreachable,
            };
            if (value.len == 0) continue;
            if (space) try text.append(allocator, ' ');
            space = false;
            try text.appendSlice(allocator, value);
        },
    };
    return text.items;
}

fn slice(source: []const u8, span: Span) []const u8 {
    return source[span.start..span.end];
}

fn validId(id: []const u8) bool {
    if (id.len == 0) return false;
    for (id) |byte| {
        if (!std.ascii.isAlphanumeric(byte) and byte != '_' and byte != '-') return false;
    }
    return true;
}

fn invalid(diagnostic: *?Diagnostic, span: Span, message: []const u8) error{InvalidMarkup} {
    diagnostic.* = .{ .span = span, .message = message };
    return error.InvalidMarkup;
}

fn findNamed(entries: anytype, name: []const u8, comptime field: []const u8) ?@FieldType(std.meta.Elem(@TypeOf(entries)), field) {
    for (entries) |entry| {
        if (std.mem.eql(u8, entry.name, name)) return @field(entry, field);
    }
    return null;
}

const TestState = struct {
    count: i64 = 0,
    label: []const u8 = "<div>",
    fn number(self: *const TestState) Value {
        return .{ .signed = self.count };
    }
    fn name(self: *const TestState) Value {
        return .{ .text = self.label };
    }
    fn increment(self: *TestState) void {
        self.count += 1;
    }
    fn atZero(self: *const TestState) bool {
        return self.count == 0;
    }
    const bindings: Bindings(TestState) = .{
        .text = &.{ .{ .name = "count", .read = number }, .{ .name = "name", .read = name } },
        .flags = &.{.{ .name = "at_zero", .read = atZero }},
        .actions = &.{.{ .name = "increment", .call = increment }},
    };
};

test "runtime markup emits view nodes and dispatches typed bindings" {
    const allocator = std.testing.allocator;
    var diagnostic: ?Diagnostic = null;
    const source = try allocator.dupe(u8,
        \\<div class="p-4">
        \\  <p>  Count: { count }  ({name})   </p>
        \\  <button id="inc" on:click={increment}>Increment</button>
        \\  <button id="other" on:click={increment} disabled={at_zero}>Other</button>
        \\</div>
    );
    var program = Program(TestState).init(allocator, source, TestState.bindings, &diagnostic) catch |err| {
        allocator.free(source);
        return err;
    };
    allocator.free(source);
    defer program.deinit();
    var state: TestState = .{};
    var frame = Frame.init(allocator);
    defer frame.deinit();
    var view = ui.View.init(allocator);
    defer view.deinit();
    try program.build(&frame, &view, &state);
    try std.testing.expectEqual(@as(f32, 16), view.getNodes()[0].layout.padding.left);
    try std.testing.expectEqualStrings("Count: 0 (<div>)", view.getNodes()[1].text);
    try std.testing.expect(view.getNodes()[3].disabled);
    program.dispatch(&state, view.getNodes()[3].action_id.?);
    try std.testing.expectEqual(@as(i64, 0), state.count);
    _ = view.handle(.{ .tab = .forward });
    const action = view.handle(.activate) orelse return error.ExpectedAction;
    program.dispatch(&state, action);
    view.begin();
    try program.build(&frame, &view, &state);
    view.finish();
    try std.testing.expectEqualStrings("Count: 1 (<div>)", view.getNodes()[1].text);
    try std.testing.expect(view.isFocused(2));
    try std.testing.expect(!view.getNodes()[3].disabled);
}

test "semantic diagnostics underline the offending token or binding" {
    const Case = struct { source: []const u8, mark: []const u8, message: []const u8 };
    const cases = [_]Case{
        .{ .source = "<p class=\"p-4 p-typo\">text</p>", .mark = "p-typo", .message = "unknown class" },
        .{ .source = "<p>olé { nope }</p>", .mark = "nope", .message = "unknown text binding" },
        .{ .source = "<button id=\"i\" on:click={oops}>X</button>", .mark = "oops", .message = "unknown action binding" },
        .{ .source = "<button id=\"i\" on:click={increment} disabled={oops}>X</button>", .mark = "oops", .message = "unknown flag binding" },
        .{ .source = "<div><p id=\"dupe\">X</p><p id=\"dupe\">Y</p></div>", .mark = "dupe", .message = "duplicate element id" },
    };
    for (cases) |case| {
        var diagnostic: ?Diagnostic = null;
        try std.testing.expectError(error.InvalidMarkup, Program(TestState).init(std.testing.allocator, case.source, TestState.bindings, &diagnostic));
        const mark = diagnostic orelse return error.MissingDiagnostic;
        try std.testing.expectEqualStrings(case.mark, slice(case.source, mark.span));
        try std.testing.expectEqualStrings(case.message, mark.message);
    }
}

test "source positions count Unicode scalars and treat CRLF as one newline" {
    const source = "first\r\nñ {oops}";
    const offset = std.mem.indexOf(u8, source, "oops").?;
    try std.testing.expectEqual(Position{ .line = 2, .column = 4 }, position(source, offset));
}

test "markup resolves custom theme colors and spacing without an example callback" {
    var bindings = TestState.bindings;
    bindings.theme = .{
        .color_overrides = &.{.{ .name = "brand", .value = 0x3fbfa0 }},
        .spacing_overrides = &.{.{ .name = "gutter", .value = 18 }},
    };
    var diagnostic: ?Diagnostic = null;
    const allocator = std.testing.allocator;
    var program = try Program(TestState).init(allocator, "<div class=\"bg-brand px-gutter gap-2\"/>", bindings, &diagnostic);
    defer program.deinit();
    var frame = Frame.init(allocator);
    defer frame.deinit();
    var view = ui.View.init(allocator);
    defer view.deinit();
    try program.build(&frame, &view, &TestState{});
    const node = view.getNodes()[0];
    try std.testing.expectEqual(ui.Color.rgb(0x3fbfa0), node.paint.fill);
    try std.testing.expectEqual(@as(f32, 18), node.layout.padding.left);
    try std.testing.expectEqual(@as(f32, 8), node.layout.gap);
}

test "markup applies grid columns and spans to the view layout" {
    const allocator = std.testing.allocator;
    var diagnostic: ?Diagnostic = null;
    var program = try Program(TestState).init(allocator,
        \\<div class="grid grid-cols-3 gap-2">
        \\  <p class="col-span-2 h-10">Overview</p>
        \\  <p>Summary</p>
        \\  <p class="col-span-3 h-10">Activity</p>
        \\</div>
    , TestState.bindings, &diagnostic);
    defer program.deinit();
    var frame = Frame.init(allocator);
    defer frame.deinit();
    var view = ui.View.init(allocator);
    defer view.deinit();
    try program.build(&frame, &view, &TestState{});
    try view.computeLayout(0, .{ .w = 316, .h = 88 });
    const nodes = view.getNodes();
    try std.testing.expectEqual(ui.Box{ .w = 208, .h = 40 }, nodes[1].box);
    try std.testing.expectEqual(ui.Box{ .x = 216, .w = 100, .h = 40 }, nodes[2].box);
    try std.testing.expectEqual(ui.Box{ .y = 48, .w = 316, .h = 40 }, nodes[3].box);
}

test "embedded markup builds from static tables and binds live Zig state" {
    var program = comptime Program(TestState).initComptime(
        "fixture.jui",
        "<div class=\"p-4\"><p>Ready {count}</p><button id=\"inc\" on:click={increment}>Add</button></div>",
        TestState.bindings,
    );
    defer program.deinit();
    const allocator = std.testing.allocator;
    var state: TestState = .{};
    var frame = Frame.init(allocator);
    defer frame.deinit();
    var view = ui.View.init(allocator);
    defer view.deinit();
    try program.build(&frame, &view, &state);
    try std.testing.expectEqualStrings("Ready 0", view.getNodes()[1].text);
    program.dispatch(&state, view.getNodes()[2].action_id.?);
    view.begin();
    try program.build(&frame, &view, &state);
    try std.testing.expectEqualStrings("Ready 1", view.getNodes()[1].text);
    try std.testing.expectEqual(@as(f32, 16), view.getNodes()[0].layout.padding.left);
}
