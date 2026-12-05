const render = @import("../render/renderer.zig");

pub const Patch = struct {
    fill: ?render.Color = null,
    radius: ?f32 = null,
    border_width: ?f32 = null,
    border_color: ?render.Color = null,
    shadow: ?render.Shadow = null,
    clears_shadow: bool = false,
    text_color: ?render.Color = null,
    opacity: ?f32 = null,
};

pub const Variants = struct {
    hover: Patch = .{},
    focus: Patch = .{},
    disabled: Patch = .{},
};

pub const Appearance = struct {
    paint: render.Paint,
    text_color: render.Color,
    opacity: f32 = 1,

    pub fn apply(self: *Appearance, patch: Patch) void {
        self.paint.fill = patch.fill orelse self.paint.fill;
        self.paint.radius = patch.radius orelse self.paint.radius;
        self.paint.border_width = patch.border_width orelse self.paint.border_width;
        self.paint.border_color = patch.border_color orelse self.paint.border_color;
        if (patch.clears_shadow or patch.shadow != null) self.paint.shadow = patch.shadow;
        self.text_color = patch.text_color orelse self.text_color;
        self.opacity = patch.opacity orelse self.opacity;
    }

    pub fn fade(self: *Appearance) void {
        self.paint.fill.a *= self.opacity;
        self.paint.border_color.a *= self.opacity;
        if (self.paint.shadow) |*shadow| shadow.color.a *= self.opacity;
        self.text_color.a *= self.opacity;
    }
};
