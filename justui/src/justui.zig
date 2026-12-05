pub const accessibility = @import("platform/accessibility.zig");
pub const app = @import("app.zig");
pub const layout = @import("layout/layout.zig");
pub const markup = @import("markup/markup.zig");
pub const native_menu = @import("platform/menu.zig");
pub const markup_app = @import("markup/app.zig");
pub const live_markup = @import("markup/live.zig");
pub const platform = @import("platform/window.zig");
pub const render = @import("render/renderer.zig");
pub const shaped = @import("text/shaped.zig");
pub const style = @import("style/style.zig");
pub const text = @import("text/text.zig");
pub const ui = @import("view.zig");
pub const widgets = @import("widgets/widgets.zig");

test {
    _ = accessibility;
    _ = app;
    _ = layout;
    _ = @import("layout/grid_fixtures.zig");
    _ = markup;
    _ = live_markup;
    _ = render;
    _ = style;
    _ = shaped;
    _ = widgets;
    _ = @import("style/theme.zig");
    _ = @import("style/utilities.zig");
    _ = text;
    _ = ui;
    _ = @import("platform/x11.zig");
    _ = @import("platform/clipboard.zig");
    _ = @import("platform/drop.zig");
}
