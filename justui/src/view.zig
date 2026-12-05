const std = @import("std");
const render_module = @import("render/renderer.zig");
const visual = @import("style/visual.zig");

pub const layout_module = @import("layout/layout.zig");

pub const SemanticId = u64;
pub const Index = usize;
pub const Size = layout_module.Size;
pub const Box = layout_module.Rect;
pub const Dimension = layout_module.Dimension;
pub const LayoutStyle = layout_module.Style;
pub const Direction = layout_module.Direction;
pub const Alignment = layout_module.Align;
pub const Justification = layout_module.Justify;
pub const Color = render_module.Color;
pub const Paint = render_module.Paint;
pub const Shadow = render_module.Shadow;

pub const Point = struct {
    x: f32,
    y: f32,
};

pub const Kind = enum { div, button, label };
pub const TextAlign = enum { left, center, right };
pub const FontWeight = @import("text/weight.zig").Weight;

pub const Options = struct {
    kind: Kind = .div,
    semantic_id: ?SemanticId = null,
    action_id: ?SemanticId = null,
    text: []const u8 = "",
    font_size: f32 = 16,
    font_weight: FontWeight = .normal,
    text_color: Color = Color.rgb(0xffffff),
    text_align: TextAlign = .left,
    disabled: bool = false,
    paint: Paint = .{ .fill = Color.transparent },
    opacity: f32 = 1,
    variants: visual.Variants = .{},
    layout: LayoutStyle = .{ .direction = .column },
    intrinsic_size: Size = .{},
};

pub const Node = struct {
    parent: ?Index,
    kind: Kind,
    semantic_id: ?SemanticId,
    action_id: ?SemanticId,
    text: []const u8,
    font_size: f32,
    font_weight: FontWeight,
    text_color: Color,
    text_align: TextAlign,
    disabled: bool,
    paint: Paint,
    opacity: f32,
    variants: visual.Variants,
    layout: LayoutStyle,
    intrinsic_size: Size,
    box: Box = .{},
};

pub const TabDirection = enum { forward, backward };

pub const Event = union(enum) {
    pointer_move: Point,
    pointer_down: Point,
    pointer_up: Point,
    pointer_leave,
    focus_lost,
    tab: TabDirection,
    activate,
};

pub const View = struct {
    allocator: std.mem.Allocator,
    nodes: std.ArrayList(Node) = .empty,
    focused: ?SemanticId = null,
    hovered: ?SemanticId = null,
    hover_target: ?Index = null,
    pressed: ?SemanticId = null,
    pointer: ?Point = null,

    pub fn init(allocator: std.mem.Allocator) View {
        return .{ .allocator = allocator };
    }

    pub fn deinit(self: *View) void {
        self.nodes.deinit(self.allocator);
    }

    pub fn begin(self: *View) void {
        self.nodes.clearRetainingCapacity();
        self.hover_target = null;
    }

    pub fn add(self: *View, parent: ?Index, options: Options) !Builder {
        if (parent) |parent_index| {
            if (parent_index >= self.nodes.items.len) return error.InvalidParent;
        }
        if (options.semantic_id) |id| {
            for (self.nodes.items) |node| {
                if (node.semantic_id == id) return error.DuplicateSemanticId;
            }
        }

        const index = self.nodes.items.len;
        try self.nodes.append(self.allocator, .{
            .parent = parent,
            .kind = options.kind,
            .semantic_id = options.semantic_id,
            .action_id = options.action_id,
            .text = options.text,
            .font_size = options.font_size,
            .font_weight = options.font_weight,
            .text_color = options.text_color,
            .text_align = options.text_align,
            .disabled = options.disabled,
            .paint = options.paint,
            .opacity = options.opacity,
            .variants = options.variants,
            .layout = options.layout,
            .intrinsic_size = options.intrinsic_size,
        });
        return .{ .view = self, .index = index };
    }

    pub fn div(self: *View, parent: ?Index, semantic_id: ?SemanticId) !Builder {
        return self.add(parent, .{ .semantic_id = semantic_id });
    }

    pub fn button(self: *View, parent: ?Index, semantic_id: SemanticId, text: []const u8) !Builder {
        return self.add(parent, .{
            .kind = .button,
            .semantic_id = semantic_id,
            .action_id = semantic_id,
            .text = text,
        });
    }

    pub fn label(self: *View, parent: ?Index, text: []const u8) !Builder {
        return self.add(parent, .{ .kind = .label, .text = text });
    }

    pub fn finish(self: *View) void {
        if (self.focused) |id| {
            if (!self.isFocusable(id)) self.focused = null;
        }
        if (self.hovered) |id| {
            if (!self.hasEnabledButton(id)) self.hovered = null;
        }
        if (self.pressed) |id| {
            if (!self.hasEnabledButton(id)) self.pressed = null;
        }
        if (self.pointer) |point| self.updateHover(point);
    }

    pub fn setIntrinsicSize(self: *View, index: Index, size: Size) void {
        if (index >= self.nodes.items.len) return;
        self.nodes.items[index].intrinsic_size = size;
    }

    pub fn setLayoutBox(self: *View, index: Index, box: Box) void {
        if (index >= self.nodes.items.len) return;
        self.nodes.items[index].box = box;
    }

    pub fn computeLayout(self: *View, root: Index, viewport: Size) !void {
        const count = self.nodes.items.len;
        if (root >= count) return error.InvalidRoot;

        const layout_nodes = try self.allocator.alloc(layout_module.Node, count);
        defer self.allocator.free(layout_nodes);
        const child_counts = try self.allocator.alloc(usize, count);
        defer self.allocator.free(child_counts);
        const child_offsets = try self.allocator.alloc(usize, count);
        defer self.allocator.free(child_offsets);
        const child_cursors = try self.allocator.alloc(usize, count);
        defer self.allocator.free(child_cursors);
        const children = try self.allocator.alloc(usize, count);
        defer self.allocator.free(children);
        const boxes = try self.allocator.alloc(Box, count);
        defer self.allocator.free(boxes);

        @memset(child_counts, 0);
        @memset(child_cursors, 0);
        for (self.nodes.items) |node| {
            if (node.parent) |parent| child_counts[parent] += 1;
        }

        var child_total: usize = 0;
        for (0..count) |index| {
            child_offsets[index] = child_total;
            child_total += child_counts[index];
        }
        for (self.nodes.items, 0..) |node, child| {
            if (node.parent) |parent| {
                const slot = child_offsets[parent] + child_cursors[parent];
                children[slot] = child;
                child_cursors[parent] += 1;
            }
        }

        for (self.nodes.items, 0..) |node, index| {
            const start = child_offsets[index];
            const end = start + child_counts[index];
            layout_nodes[index] = .{
                .style = node.layout,
                .children = children[start..end],
                .intrinsic = node.intrinsic_size,
            };
        }

        try layout_module.compute(self.allocator, layout_nodes, root, viewport, boxes);
        for (boxes, 0..) |box, index| self.nodes.items[index].box = box;
    }

    pub fn getNodes(self: *const View) []const Node {
        return self.nodes.items;
    }

    pub fn isFocused(self: *const View, index: Index) bool {
        return self.nodeId(index) != null and self.nodeId(index) == self.focused;
    }

    pub fn isHovered(self: *const View, index: Index) bool {
        if (index >= self.nodes.items.len) return false;
        const node = self.nodes.items[index];
        if (node.kind == .button) return node.semantic_id != null and node.semantic_id == self.hovered;

        var target = self.hover_target;
        while (target) |hit| : (target = self.nodes.items[hit].parent) {
            if (hit == index) return true;
        }
        return false;
    }

    pub fn isPressed(self: *const View, index: Index) bool {
        return self.nodeId(index) != null and self.nodeId(index) == self.pressed;
    }

    pub fn handle(self: *View, event: Event) ?SemanticId {
        switch (event) {
            .pointer_move => |point| {
                self.pointer = point;
                self.updateHover(point);
            },
            .pointer_down => |point| {
                self.pointer = point;
                self.updateHover(point);
                self.pressed = null;
                if (self.buttonAt(self.hover_target)) |index| {
                    const node = self.nodes.items[index];
                    self.focused = node.semantic_id;
                    self.pressed = node.semantic_id;
                }
            },
            .pointer_up => |point| {
                self.pointer = point;
                self.updateHover(point);
                const was_pressed = self.pressed;
                self.pressed = null;
                if (was_pressed) |pressed_id| {
                    if (self.buttonAt(self.hover_target)) |index| {
                        const node = self.nodes.items[index];
                        if (node.semantic_id == pressed_id and !node.disabled) return node.action_id;
                    }
                }
            },
            .pointer_leave => {
                self.pointer = null;
                self.hovered = null;
                self.hover_target = null;
            },
            .focus_lost => {
                self.pointer = null;
                self.hovered = null;
                self.hover_target = null;
                self.pressed = null;
            },
            .tab => |direction| self.moveFocus(direction),
            .activate => {
                if (self.focused) |id| {
                    if (self.findFocusable(id)) |index| return self.nodes.items[index].action_id;
                }
            },
        }
        return null;
    }

    pub fn refreshHover(self: *View) void {
        if (self.pointer) |point| self.updateHover(point);
    }

    fn nodeId(self: *const View, index: Index) ?SemanticId {
        if (index >= self.nodes.items.len) return null;
        return self.nodes.items[index].semantic_id;
    }

    fn isFocusable(self: *const View, id: SemanticId) bool {
        return self.findFocusable(id) != null;
    }

    fn hasEnabledButton(self: *const View, id: SemanticId) bool {
        for (self.nodes.items) |node| {
            if (node.kind == .button and node.semantic_id == id and !node.disabled) return true;
        }
        return false;
    }

    fn findFocusable(self: *const View, id: SemanticId) ?Index {
        for (self.nodes.items, 0..) |node, index| {
            if (node.kind == .button and node.semantic_id == id and !node.disabled) return index;
        }
        return null;
    }

    fn hitNode(self: *const View, point: Point) ?Index {
        var index = self.nodes.items.len;
        while (index > 0) {
            index -= 1;
            if (contains(self.nodes.items[index].box, point)) return index;
        }
        return null;
    }

    fn buttonAt(self: *const View, target: ?Index) ?Index {
        var index = target orelse return null;
        while (true) {
            const node = self.nodes.items[index];
            if (node.kind == .button) return if (node.disabled) null else index;
            index = node.parent orelse return null;
        }
    }

    fn updateHover(self: *View, point: Point) void {
        self.hover_target = self.hitNode(point);
        self.hovered = if (self.buttonAt(self.hover_target)) |index| self.nodes.items[index].semantic_id else null;
    }

    fn contains(box: Box, point: Point) bool {
        return point.x >= box.x and point.y >= box.y and
            point.x < box.x + box.w and point.y < box.y + box.h;
    }

    fn moveFocus(self: *View, direction: TabDirection) void {
        var first: ?SemanticId = null;
        var last: ?SemanticId = null;
        var next: ?SemanticId = null;
        var previous: ?SemanticId = null;
        var current_seen = false;

        for (self.nodes.items) |node| {
            if (node.kind != .button or node.disabled) continue;
            const id = node.semantic_id orelse continue;
            if (first == null) first = id;
            if (current_seen and next == null) next = id;
            if (self.focused == id) {
                current_seen = true;
                previous = last;
            }
            last = id;
        }

        if (first == null) {
            self.focused = null;
            return;
        }

        switch (direction) {
            .forward => self.focused = if (self.focused == null or !current_seen) first else next orelse first,
            .backward => {
                if (self.focused == null or !current_seen) {
                    self.focused = last;
                } else if (previous) |id| {
                    self.focused = id;
                } else {
                    self.focused = last;
                }
            },
        }
    }
};

pub const Builder = struct {
    view: *View,
    index: Index,

    pub fn text(self: Builder, value: []const u8) Builder {
        self.view.nodes.items[self.index].text = value;
        return self;
    }

    pub fn textStyle(self: Builder, size: f32, color: Color) Builder {
        self.view.nodes.items[self.index].font_size = size;
        self.view.nodes.items[self.index].text_color = color;
        return self;
    }

    pub fn fill(self: Builder, color: Color) Builder {
        self.view.nodes.items[self.index].paint.fill = color;
        return self;
    }

    pub fn radius(self: Builder, value: f32) Builder {
        self.view.nodes.items[self.index].paint.radius = value;
        return self;
    }

    pub fn border(self: Builder, border_width: f32, color: Color) Builder {
        self.view.nodes.items[self.index].paint.border_width = border_width;
        self.view.nodes.items[self.index].paint.border_color = color;
        return self;
    }

    pub fn padding(self: Builder, value: f32) Builder {
        self.view.nodes.items[self.index].layout.padding = .{
            .top = value,
            .right = value,
            .bottom = value,
            .left = value,
        };
        return self;
    }

    pub fn gap(self: Builder, value: f32) Builder {
        self.view.nodes.items[self.index].layout.gap = value;
        return self;
    }

    pub fn row(self: Builder) Builder {
        self.view.nodes.items[self.index].layout.direction = .row;
        return self;
    }

    pub fn column(self: Builder) Builder {
        self.view.nodes.items[self.index].layout.direction = .column;
        return self;
    }

    pub fn width(self: Builder, value: Dimension) Builder {
        self.view.nodes.items[self.index].layout.width = value;
        return self;
    }

    pub fn height(self: Builder, value: Dimension) Builder {
        self.view.nodes.items[self.index].layout.height = value;
        return self;
    }

    pub fn grow(self: Builder, value: f32) Builder {
        self.view.nodes.items[self.index].layout.flex_grow = value;
        return self;
    }

    pub fn disabled(self: Builder, value: bool) Builder {
        self.view.nodes.items[self.index].disabled = value;
        return self;
    }

    pub fn onClick(self: Builder, action_id: SemanticId) Builder {
        self.view.nodes.items[self.index].action_id = action_id;
        return self;
    }

    pub fn intrinsicSize(self: Builder, size: Size) Builder {
        self.view.nodes.items[self.index].intrinsic_size = size;
        return self;
    }
};

test "rebuild retains focus, hover and press by semantic id" {
    var view = View.init(std.testing.allocator);
    defer view.deinit();

    _ = try view.button(null, 10, "Increment");
    view.setLayoutBox(0, .{ .x = 0, .y = 0, .w = 100, .h = 32 });
    _ = view.handle(.{ .pointer_down = .{ .x = 10, .y = 10 } });
    try std.testing.expectEqual(@as(?SemanticId, 10), view.focused);
    try std.testing.expectEqual(@as(?SemanticId, 10), view.hovered);
    try std.testing.expectEqual(@as(?SemanticId, 10), view.pressed);

    view.begin();
    _ = try view.button(null, 10, "Increment");
    view.setLayoutBox(0, .{ .x = 0, .y = 0, .w = 100, .h = 32 });
    view.finish();
    try std.testing.expect(view.isFocused(0));
    try std.testing.expect(view.isHovered(0));
    try std.testing.expect(view.isPressed(0));
}

test "pointer dispatch requires matching press and release" {
    var view = View.init(std.testing.allocator);
    defer view.deinit();

    _ = try view.button(null, 1, "One");
    _ = try view.button(null, 2, "Two");
    view.setLayoutBox(0, .{ .x = 0, .y = 0, .w = 40, .h = 30 });
    view.setLayoutBox(1, .{ .x = 50, .y = 0, .w = 40, .h = 30 });
    _ = view.handle(.{ .pointer_down = .{ .x = 10, .y = 10 } });
    try std.testing.expectEqual(@as(?SemanticId, null), view.handle(.{ .pointer_up = .{ .x = 60, .y = 10 } }));

    _ = view.handle(.{ .pointer_down = .{ .x = 10, .y = 10 } });
    try std.testing.expectEqual(@as(?SemanticId, 1), view.handle(.{ .pointer_up = .{ .x = 10, .y = 10 } }));
}

test "topmost hit, focus wrapping and disabled focus skip" {
    var view = View.init(std.testing.allocator);
    defer view.deinit();

    _ = try view.button(null, 1, "One");
    var disabled_button = try view.button(null, 2, "Disabled");
    _ = disabled_button.disabled(true);
    _ = try view.button(null, 3, "Three");
    view.setLayoutBox(0, .{ .x = 0, .y = 0, .w = 60, .h = 40 });
    view.setLayoutBox(1, .{ .x = 20, .y = 0, .w = 60, .h = 40 });
    view.setLayoutBox(2, .{ .x = 0, .y = 0, .w = 60, .h = 40 });

    _ = view.handle(.{ .pointer_down = .{ .x = 30, .y = 10 } });
    try std.testing.expectEqual(@as(?SemanticId, 3), view.focused);
    _ = view.handle(.{ .tab = .forward });
    try std.testing.expectEqual(@as(?SemanticId, 1), view.focused);
    _ = view.handle(.{ .tab = .backward });
    try std.testing.expectEqual(@as(?SemanticId, 3), view.focused);
}

test "activation returns action id and removed or disabled focus is cleared" {
    var view = View.init(std.testing.allocator);
    defer view.deinit();

    var save_button = try view.button(null, 4, "Save");
    _ = save_button.onClick(99);
    _ = view.handle(.{ .tab = .forward });
    try std.testing.expectEqual(@as(?SemanticId, 99), view.handle(.activate));

    view.begin();
    var disabled_save = try view.button(null, 4, "Save");
    _ = disabled_save.disabled(true);
    view.finish();
    try std.testing.expectEqual(@as(?SemanticId, null), view.focused);
    try std.testing.expectEqual(@as(?SemanticId, null), view.handle(.activate));
}

test "computeLayout exports layout module boxes on the view nodes" {
    var view = View.init(std.testing.allocator);
    defer view.deinit();

    const root = try view.div(null, null);
    var child = try view.button(root.index, 7, "Go");
    _ = child.width(.{ .px = 50 }).height(.{ .px = 20 }).intrinsicSize(.{ .w = 20, .h = 10 });
    try view.computeLayout(root.index, .{ .w = 120, .h = 60 });

    const nodes = view.getNodes();
    try std.testing.expectEqual(@as(f32, 120), nodes[0].box.w);
    try std.testing.expectEqual(@as(f32, 60), nodes[0].box.h);
    try std.testing.expectEqual(@as(f32, 50), nodes[1].box.w);
    try std.testing.expectEqual(@as(f32, 20), nodes[1].box.h);
}

test "hover follows the hit path for elements without semantic IDs" {
    var view = View.init(std.testing.allocator);
    defer view.deinit();
    const root = try view.div(null, null);
    const left = try view.div(root.index, null);
    const right = try view.label(root.index, "Right");
    view.setLayoutBox(root.index, .{ .w = 200, .h = 100 });
    view.setLayoutBox(left.index, .{ .w = 100, .h = 100 });
    view.setLayoutBox(right.index, .{ .x = 100, .w = 100, .h = 100 });
    _ = view.handle(.{ .pointer_move = .{ .x = 150, .y = 50 } });
    try std.testing.expect(view.isHovered(root.index));
    try std.testing.expect(!view.isHovered(left.index));
    try std.testing.expect(view.isHovered(right.index));
    _ = view.handle(.pointer_leave);
    try std.testing.expect(!view.isHovered(root.index));
    try std.testing.expect(!view.isHovered(right.index));
}
