pub const app = @import("app.zig");
pub const layout = @import("layout/layout.zig");
pub const markup = @import("markup/markup.zig");
pub const platform = @import("platform/window.zig");
pub const render = @import("render/renderer.zig");
pub const text = @import("text/text.zig");
pub const ui = @import("view.zig");

test {
    _ = layout;
    _ = markup;
    _ = render;
    _ = text;
    _ = ui;
    _ = @import("platform/x11.zig");
}
