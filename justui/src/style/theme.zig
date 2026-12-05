const std = @import("std");

/// A named opaque color override. Names use Tailwind's `family-shade` form,
/// such as `blue-500`; any other name can extend the built-in palette.
pub const ColorOverride = struct {
    name: []const u8,
    value: u24,
};

/// A named spacing override. Values are expressed in pixels.
pub const SpacingOverride = struct {
    name: []const u8,
    value: f32,
};

/// Named theme overrides take precedence over the built-in Tailwind defaults.
/// When a name appears more than once, its last override wins.
pub const Theme = struct {
    /// Overrides and extensions to the built-in opaque color palette.
    color_overrides: []const ColorOverride = &.{},
    /// Overrides and extensions to the built-in pixel spacing scale.
    spacing_overrides: []const SpacingOverride = &.{},

    /// Resolve a named opaque color to RGB. Unknown names return `null`.
    pub fn color(self: Theme, name: []const u8) ?u24 {
        var index = self.color_overrides.len;
        while (index > 0) {
            index -= 1;
            const override = self.color_overrides[index];
            if (std.mem.eql(u8, override.name, name)) return override.value;
        }
        return paletteColor(name);
    }

    /// Resolve a named spacing value in pixels. Unknown names return `null`.
    pub fn spacing(self: Theme, name: []const u8) ?f32 {
        var index = self.spacing_overrides.len;
        while (index > 0) {
            index -= 1;
            const override = self.spacing_overrides[index];
            if (std.mem.eql(u8, override.name, name)) return override.value;
        }
        return defaultSpacing(name);
    }
};

/// The built-in Tailwind-compatible theme.
pub const default: Theme = .{};

const PaletteFamily = struct {
    name: []const u8,
    shades: [11]u24,
};

// Palette values are pinned to Tailwind CSS v3.4.17. Deprecated aliases
// (lightBlue, warmGray, trueGray, coolGray, and blueGray) are intentionally
// omitted. `transparent` is not opaque RGB and belongs in utility parsing.
// Source: https://raw.githubusercontent.com/tailwindlabs/tailwindcss/v3.4.17/src/public/colors.js
const palette = [_]PaletteFamily{
    .{ .name = "slate", .shades = .{ 0xf8fafc, 0xf1f5f9, 0xe2e8f0, 0xcbd5e1, 0x94a3b8, 0x64748b, 0x475569, 0x334155, 0x1e293b, 0x0f172a, 0x020617 } },
    .{ .name = "gray", .shades = .{ 0xf9fafb, 0xf3f4f6, 0xe5e7eb, 0xd1d5db, 0x9ca3af, 0x6b7280, 0x4b5563, 0x374151, 0x1f2937, 0x111827, 0x030712 } },
    .{ .name = "zinc", .shades = .{ 0xfafafa, 0xf4f4f5, 0xe4e4e7, 0xd4d4d8, 0xa1a1aa, 0x71717a, 0x52525b, 0x3f3f46, 0x27272a, 0x18181b, 0x09090b } },
    .{ .name = "neutral", .shades = .{ 0xfafafa, 0xf5f5f5, 0xe5e5e5, 0xd4d4d4, 0xa3a3a3, 0x737373, 0x525252, 0x404040, 0x262626, 0x171717, 0x0a0a0a } },
    .{ .name = "stone", .shades = .{ 0xfafaf9, 0xf5f5f4, 0xe7e5e4, 0xd6d3d1, 0xa8a29e, 0x78716c, 0x57534e, 0x44403c, 0x292524, 0x1c1917, 0x0c0a09 } },
    .{ .name = "red", .shades = .{ 0xfef2f2, 0xfee2e2, 0xfecaca, 0xfca5a5, 0xf87171, 0xef4444, 0xdc2626, 0xb91c1c, 0x991b1b, 0x7f1d1d, 0x450a0a } },
    .{ .name = "orange", .shades = .{ 0xfff7ed, 0xffedd5, 0xfed7aa, 0xfdba74, 0xfb923c, 0xf97316, 0xea580c, 0xc2410c, 0x9a3412, 0x7c2d12, 0x431407 } },
    .{ .name = "amber", .shades = .{ 0xfffbeb, 0xfef3c7, 0xfde68a, 0xfcd34d, 0xfbbf24, 0xf59e0b, 0xd97706, 0xb45309, 0x92400e, 0x78350f, 0x451a03 } },
    .{ .name = "yellow", .shades = .{ 0xfefce8, 0xfef9c3, 0xfef08a, 0xfde047, 0xfacc15, 0xeab308, 0xca8a04, 0xa16207, 0x854d0e, 0x713f12, 0x422006 } },
    .{ .name = "lime", .shades = .{ 0xf7fee7, 0xecfccb, 0xd9f99d, 0xbef264, 0xa3e635, 0x84cc16, 0x65a30d, 0x4d7c0f, 0x3f6212, 0x365314, 0x1a2e05 } },
    .{ .name = "green", .shades = .{ 0xf0fdf4, 0xdcfce7, 0xbbf7d0, 0x86efac, 0x4ade80, 0x22c55e, 0x16a34a, 0x15803d, 0x166534, 0x14532d, 0x052e16 } },
    .{ .name = "emerald", .shades = .{ 0xecfdf5, 0xd1fae5, 0xa7f3d0, 0x6ee7b7, 0x34d399, 0x10b981, 0x059669, 0x047857, 0x065f46, 0x064e3b, 0x022c22 } },
    .{ .name = "teal", .shades = .{ 0xf0fdfa, 0xccfbf1, 0x99f6e4, 0x5eead4, 0x2dd4bf, 0x14b8a6, 0x0d9488, 0x0f766e, 0x115e59, 0x134e4a, 0x042f2e } },
    .{ .name = "cyan", .shades = .{ 0xecfeff, 0xcffafe, 0xa5f3fc, 0x67e8f9, 0x22d3ee, 0x06b6d4, 0x0891b2, 0x0e7490, 0x155e75, 0x164e63, 0x083344 } },
    .{ .name = "sky", .shades = .{ 0xf0f9ff, 0xe0f2fe, 0xbae6fd, 0x7dd3fc, 0x38bdf8, 0x0ea5e9, 0x0284c7, 0x0369a1, 0x075985, 0x0c4a6e, 0x082f49 } },
    .{ .name = "blue", .shades = .{ 0xeff6ff, 0xdbeafe, 0xbfdbfe, 0x93c5fd, 0x60a5fa, 0x3b82f6, 0x2563eb, 0x1d4ed8, 0x1e40af, 0x1e3a8a, 0x172554 } },
    .{ .name = "indigo", .shades = .{ 0xeef2ff, 0xe0e7ff, 0xc7d2fe, 0xa5b4fc, 0x818cf8, 0x6366f1, 0x4f46e5, 0x4338ca, 0x3730a3, 0x312e81, 0x1e1b4b } },
    .{ .name = "violet", .shades = .{ 0xf5f3ff, 0xede9fe, 0xddd6fe, 0xc4b5fd, 0xa78bfa, 0x8b5cf6, 0x7c3aed, 0x6d28d9, 0x5b21b6, 0x4c1d95, 0x2e1065 } },
    .{ .name = "purple", .shades = .{ 0xfaf5ff, 0xf3e8ff, 0xe9d5ff, 0xd8b4fe, 0xc084fc, 0xa855f7, 0x9333ea, 0x7e22ce, 0x6b21a8, 0x581c87, 0x3b0764 } },
    .{ .name = "fuchsia", .shades = .{ 0xfdf4ff, 0xfae8ff, 0xf5d0fe, 0xf0abfc, 0xe879f9, 0xd946ef, 0xc026d3, 0xa21caf, 0x86198f, 0x701a75, 0x4a044e } },
    .{ .name = "pink", .shades = .{ 0xfdf2f8, 0xfce7f3, 0xfbcfe8, 0xf9a8d4, 0xf472b6, 0xec4899, 0xdb2777, 0xbe185d, 0x9d174d, 0x831843, 0x500724 } },
    .{ .name = "rose", .shades = .{ 0xfff1f2, 0xffe4e6, 0xfecdd3, 0xfda4af, 0xfb7185, 0xf43f5e, 0xe11d48, 0xbe123c, 0x9f1239, 0x881337, 0x4c0519 } },
};

const shade_names = [_][]const u8{ "50", "100", "200", "300", "400", "500", "600", "700", "800", "900", "950" };

fn paletteColor(name: []const u8) ?u24 {
    if (std.mem.eql(u8, name, "black")) return 0x000000;
    if (std.mem.eql(u8, name, "white")) return 0xffffff;

    const separator = std.mem.lastIndexOfScalar(u8, name, '-') orelse return null;
    const family_name = name[0..separator];
    const shade_name = name[separator + 1 ..];

    var shade_index: ?usize = null;
    for (shade_names, 0..) |candidate, index| {
        if (std.mem.eql(u8, candidate, shade_name)) {
            shade_index = index;
            break;
        }
    }
    const index = shade_index orelse return null;

    for (palette) |family| {
        if (std.mem.eql(u8, family.name, family_name)) return family.shades[index];
    }
    return null;
}

const SpacingEntry = struct {
    name: []const u8,
    value: f32,
};

// Tailwind's standard spacing keys, represented as their conventional 4px
// unit values (with `px` equal to 1px). Fractional keys remain exact in f32.
const spacing_scale = [_]SpacingEntry{
    .{ .name = "0", .value = 0 },
    .{ .name = "px", .value = 1 },
    .{ .name = "0.5", .value = 2 },
    .{ .name = "1", .value = 4 },
    .{ .name = "1.5", .value = 6 },
    .{ .name = "2", .value = 8 },
    .{ .name = "2.5", .value = 10 },
    .{ .name = "3", .value = 12 },
    .{ .name = "3.5", .value = 14 },
    .{ .name = "4", .value = 16 },
    .{ .name = "5", .value = 20 },
    .{ .name = "6", .value = 24 },
    .{ .name = "7", .value = 28 },
    .{ .name = "8", .value = 32 },
    .{ .name = "9", .value = 36 },
    .{ .name = "10", .value = 40 },
    .{ .name = "11", .value = 44 },
    .{ .name = "12", .value = 48 },
    .{ .name = "14", .value = 56 },
    .{ .name = "16", .value = 64 },
    .{ .name = "20", .value = 80 },
    .{ .name = "24", .value = 96 },
    .{ .name = "28", .value = 112 },
    .{ .name = "32", .value = 128 },
    .{ .name = "36", .value = 144 },
    .{ .name = "40", .value = 160 },
    .{ .name = "44", .value = 176 },
    .{ .name = "48", .value = 192 },
    .{ .name = "52", .value = 208 },
    .{ .name = "56", .value = 224 },
    .{ .name = "60", .value = 240 },
    .{ .name = "64", .value = 256 },
    .{ .name = "72", .value = 288 },
    .{ .name = "80", .value = 320 },
    .{ .name = "96", .value = 384 },
};

fn defaultSpacing(name: []const u8) ?f32 {
    for (spacing_scale) |entry| {
        if (std.mem.eql(u8, entry.name, name)) return entry.value;
    }
    return null;
}

test "default theme resolves Tailwind colors and rejects unknown names" {
    try std.testing.expectEqual(@as(?u24, 0x3b82f6), default.color("blue-500"));
    try std.testing.expectEqual(@as(?u24, 0x0c0a09), default.color("stone-950"));
    try std.testing.expectEqual(@as(?u24, 0xffffff), default.color("white"));
    try std.testing.expectEqual(@as(?u24, 0x000000), default.color("black"));
    try std.testing.expectEqual(@as(?u24, null), default.color("lightBlue-500"));
    try std.testing.expectEqual(@as(?u24, null), default.color("transparent"));
    try std.testing.expectEqual(@as(?u24, null), default.color("blue-550"));
}

test "default spacing only accepts standard keys" {
    try std.testing.expectEqual(@as(?f32, 1), default.spacing("px"));
    try std.testing.expectEqual(@as(?f32, 2), default.spacing("0.5"));
    try std.testing.expectEqual(@as(?f32, 4), default.spacing("1"));
    try std.testing.expectEqual(@as(?f32, 384), default.spacing("96"));
    try std.testing.expectEqual(@as(?f32, null), default.spacing("13"));
}

test "theme overrides defaults and extends both scales" {
    const theme = Theme{
        .color_overrides = &.{
            .{ .name = "blue-500", .value = 0x123456 },
            .{ .name = "brand-500", .value = 0xaabbcc },
        },
        .spacing_overrides = &.{
            .{ .name = "4", .value = 18 },
            .{ .name = "compact", .value = 3.5 },
        },
    };

    try std.testing.expectEqual(@as(?u24, 0x123456), theme.color("blue-500"));
    try std.testing.expectEqual(@as(?u24, 0xaabbcc), theme.color("brand-500"));
    try std.testing.expectEqual(@as(?u24, 0xef4444), theme.color("red-500"));
    try std.testing.expectEqual(@as(?f32, 18), theme.spacing("4"));
    try std.testing.expectEqual(@as(?f32, 3.5), theme.spacing("compact"));
    try std.testing.expectEqual(@as(?f32, 8), theme.spacing("2"));
}

test "last duplicate override wins" {
    const theme = Theme{
        .color_overrides = &.{
            .{ .name = "brand-500", .value = 0x111111 },
            .{ .name = "brand-500", .value = 0x222222 },
        },
        .spacing_overrides = &.{
            .{ .name = "custom", .value = 2 },
            .{ .name = "custom", .value = 3 },
        },
    };
    try std.testing.expectEqual(@as(?u24, 0x222222), theme.color("brand-500"));
    try std.testing.expectEqual(@as(?f32, 3), theme.spacing("custom"));
}

comptime {
    const theme = Theme{
        .color_overrides = &.{
            .{ .name = "blue-500", .value = 0x123456 },
            .{ .name = "brand-500", .value = 0xaabbcc },
        },
        .spacing_overrides = &.{
            .{ .name = "4", .value = 18 },
            .{ .name = "compact", .value = 3.5 },
        },
    };
    if (theme.color("blue-500") != @as(?u24, 0x123456)) @compileError("comptime color override failed");
    if (theme.color("brand-500") != @as(?u24, 0xaabbcc)) @compileError("comptime color extension failed");
    if (theme.color("green-500") != @as(?u24, 0x22c55e)) @compileError("comptime default color failed");
    if (theme.spacing("4") != @as(?f32, 18)) @compileError("comptime spacing override failed");
    if (theme.spacing("compact") != @as(?f32, 3.5)) @compileError("comptime spacing extension failed");
    if (theme.spacing("0.5") != @as(?f32, 2)) @compileError("comptime default spacing failed");
}
