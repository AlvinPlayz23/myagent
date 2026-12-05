const std = @import("std");
const ft = @cImport({
    @cInclude("ft2build.h");
    @cInclude("freetype/freetype.h");
    @cInclude("freetype/ftsynth.h");
});
const render = @import("../render/renderer.zig");

pub const Renderer = render.Renderer;
pub const Rect = render.Rect;
pub const Color = render.Color;

pub const Size = struct { w: f32, h: f32 };
pub const Weight = @import("weight.zig").Weight;
pub const Text = @import("shaped.zig").Text;
pub const Selection = @import("shaped.zig").Selection;

pub const atlas_size: u32 = render.atlas_size;
const raster_size: u32 = 48;
const atlas_cell_size: u32 = 72;
const cells_per_axis = atlas_size / atlas_cell_size;
const atlas_capacity = cells_per_axis * cells_per_axis;
const glyph_load_flags = ft.FT_LOAD_DEFAULT | ft.FT_LOAD_NO_BITMAP;

const GlyphMetrics = struct {
    index: ft.FT_UInt,
    advance: f32,
};

const GlyphImage = struct {
    x: u32 = 0,
    y: u32 = 0,
    width: u32 = 0,
    height: u32 = 0,
    bearing_x: i32 = 0,
    bearing_y: i32 = 0,
    visible: bool = false,
};

const AtlasSlot = struct {
    key: u32 = 0,
    image: GlyphImage = .{},
    last_used: u64 = 0,
    occupied: bool = false,
};

const AtlasCache = struct {
    slots: [atlas_capacity]AtlasSlot = [_]AtlasSlot{.{}} ** atlas_capacity,
    indices: std.AutoHashMap(u32, u16),
    clock: u64 = 0,

    fn init(allocator: std.mem.Allocator) AtlasCache {
        return .{ .indices = std.AutoHashMap(u32, u16).init(allocator) };
    }

    fn deinit(self: *AtlasCache) void {
        self.indices.deinit();
    }

    fn lookup(self: *AtlasCache, key: u32) ?GlyphImage {
        const slot_index = self.indices.get(key) orelse return null;
        self.clock += 1;
        self.slots[slot_index].last_used = self.clock;
        return self.slots[slot_index].image;
    }

    fn reserve(self: *AtlasCache, renderer: anytype) !u16 {
        for (&self.slots, 0..) |*slot, index| {
            if (!slot.occupied) return @intCast(index);
        }

        renderer.flush();
        var oldest: usize = 0;
        for (self.slots[1..], 1..) |slot, index| {
            if (slot.last_used < self.slots[oldest].last_used) oldest = index;
        }
        _ = self.indices.remove(self.slots[oldest].key);
        self.slots[oldest].occupied = false;
        return @intCast(oldest);
    }

    fn store(self: *AtlasCache, key: u32, index: u16, image: GlyphImage) !void {
        self.clock += 1;
        try self.indices.put(key, index);
        self.slots[index] = .{ .key = key, .image = image, .last_used = self.clock, .occupied = true };
    }
};

pub const Font = struct {
    allocator: std.mem.Allocator,
    library: ft.FT_Library,
    face: ft.FT_Face,
    atlas: AtlasCache,
    ascender: f32,
    line_height: f32,

    pub fn init(allocator: std.mem.Allocator, path: [:0]const u8) !Font {
        var font: Font = .{
            .allocator = allocator,
            .library = null,
            .face = null,
            .atlas = AtlasCache.init(allocator),
            .ascender = 0,
            .line_height = 0,
        };
        errdefer font.atlas.deinit();

        if (ft.FT_Init_FreeType(&font.library) != 0) return error.FreeTypeInitFailed;
        errdefer _ = ft.FT_Done_FreeType(font.library);
        if (ft.FT_New_Face(font.library, path, 0, &font.face) != 0) return error.FontLoadFailed;
        errdefer _ = ft.FT_Done_Face(font.face);
        if (ft.FT_Set_Pixel_Sizes(font.face, 0, raster_size) != 0) return error.FontSizeFailed;

        const metrics = font.face.*.size.*.metrics;
        font.ascender = from26Dot6(metrics.ascender);
        font.line_height = from26Dot6(metrics.height);
        if (font.line_height <= 0) font.line_height = from26Dot6(metrics.ascender - metrics.descender);
        return font;
    }

    pub fn deinit(self: *Font) void {
        self.atlas.deinit();
        _ = ft.FT_Done_Face(self.face);
        _ = ft.FT_Done_FreeType(self.library);
    }

    pub fn measure(self: *Font, text: []const u8, size: f32, max_width: ?f32) !Size {
        return self.measureStyled(text, size, max_width, .normal);
    }

    pub fn measureStyled(self: *Font, text: []const u8, size: f32, max_width: ?f32, weight: Weight) !Size {
        try validateSize(size);
        var emitter = NoopEmitter{};
        return layoutText(self.allocator, text, size / @as(f32, @floatFromInt(raster_size)), self.line_height, max_width, weight, self, &emitter);
    }

    /// Keep this font paired with one renderer: the cache indexes that renderer's atlas.
    pub fn draw(self: *Font, renderer: *Renderer, text: []const u8, bounds: Rect, size: f32, color: Color, clip: ?Rect) !void {
        return self.drawStyled(renderer, text, bounds, size, color, clip, .normal);
    }

    /// Keep this font paired with one renderer: the cache indexes that renderer's atlas.
    pub fn drawStyled(self: *Font, renderer: *Renderer, text: []const u8, bounds: Rect, size: f32, color: Color, clip: ?Rect, weight: Weight) !void {
        try validateSize(size);
        var emitter = GlyphEmitter{
            .font = self,
            .renderer = renderer,
            .bounds = bounds,
            .scale = size / @as(f32, @floatFromInt(raster_size)),
            .color = color,
            .clip = clip,
            .weight = weight,
        };
        _ = try layoutText(self.allocator, text, emitter.scale, self.line_height, if (bounds.w > 0) bounds.w else null, weight, self, &emitter);
    }

    fn glyphMetrics(self: *Font, codepoint: u32, weight: Weight) !GlyphMetrics {
        const index = self.glyphIndex(codepoint);
        if (ft.FT_Load_Glyph(self.face, index, glyph_load_flags) != 0) return error.GlyphLoadFailed;
        const slot = self.face.*.glyph orelse return error.GlyphLoadFailed;
        applyWeight(slot, weight);
        return .{ .index = index, .advance = from26Dot6(slot.*.advance.x) };
    }

    fn glyphIndex(self: *Font, codepoint: u32) ft.FT_UInt {
        const index = ft.FT_Get_Char_Index(self.face, @intCast(codepoint));
        if (index != 0 or codepoint == '?') return index;
        const replacement = ft.FT_Get_Char_Index(self.face, 0xfffd);
        if (replacement != 0) return replacement;
        const question = ft.FT_Get_Char_Index(self.face, '?');
        return if (question != 0) question else index;
    }

    fn kerning(self: *Font, left: ft.FT_UInt, right: ft.FT_UInt) f32 {
        if (left == 0 or right == 0 or !ft.FT_HAS_KERNING(self.face)) return 0;
        var delta: ft.FT_Vector = .{ .x = 0, .y = 0 };
        if (ft.FT_Get_Kerning(self.face, left, right, ft.FT_KERNING_DEFAULT, &delta) != 0) return 0;
        return from26Dot6(delta.x);
    }

    fn glyphImage(self: *Font, renderer: *Renderer, codepoint: u32, index: ft.FT_UInt, weight: Weight) !GlyphImage {
        const key = glyphCacheKey(codepoint, weight);
        if (self.atlas.lookup(key)) |image| return image;

        const slot_index = try self.atlas.reserve(renderer);
        if (ft.FT_Load_Glyph(self.face, index, glyph_load_flags) != 0) return error.GlyphLoadFailed;
        const glyph_slot = self.face.*.glyph orelse return error.GlyphLoadFailed;
        applyWeight(glyph_slot, weight);
        if (ft.FT_Render_Glyph(glyph_slot, ft.FT_RENDER_MODE_SDF) != 0) return error.GlyphRenderFailed;
        const bitmap = glyph_slot.*.bitmap;
        var image = GlyphImage{
            .bearing_x = glyph_slot.*.bitmap_left,
            .bearing_y = glyph_slot.*.bitmap_top,
        };

        if (bitmap.width != 0 and bitmap.rows != 0) {
            if (bitmap.pixel_mode != ft.FT_PIXEL_MODE_GRAY) return error.UnsupportedGlyphPixelMode;
            if (bitmap.width > atlas_cell_size or bitmap.rows > atlas_cell_size) return error.GlyphTooLarge;
            const width: usize = @intCast(bitmap.width);
            const height: usize = @intCast(bitmap.rows);
            const pitch: isize = @intCast(bitmap.pitch);
            const abs_pitch: usize = @intCast(if (pitch < 0) -pitch else pitch);
            if (abs_pitch < width) return error.InvalidGlyphPitch;
            const source = bitmap.buffer orelse return error.GlyphRenderFailed;
            const pixels = try self.allocator.alloc(u8, width * height);
            defer self.allocator.free(pixels);
            for (0..height) |row| {
                const offset = row * abs_pitch;
                const src: [*]const u8 = if (pitch < 0) source - offset else source + offset;
                @memcpy(pixels[row * width ..][0..width], src[0..width]);
            }

            const cell_x = (@as(u32, slot_index) % cells_per_axis) * atlas_cell_size;
            const cell_y = (@as(u32, slot_index) / cells_per_axis) * atlas_cell_size;
            renderer.uploadGlyph(cell_x, cell_y, @intCast(width), @intCast(height), pixels);
            image.x = cell_x;
            image.y = cell_y;
            image.width = @intCast(width);
            image.height = @intCast(height);
            image.visible = true;
        }

        try self.atlas.store(key, slot_index, image);
        return image;
    }
};

fn applyWeight(slot: ft.FT_GlyphSlot, weight: Weight) void {
    if (weight == .bold) ft.FT_GlyphSlot_Embolden(slot);
}

fn glyphCacheKey(codepoint: u32, weight: Weight) u32 {
    return codepoint * 2 + @as(u32, @intFromEnum(weight));
}

const Scalar = struct {
    codepoint: u32,
    glyph_index: ft.FT_UInt,
    advance: f32,
};

const NoopEmitter = struct {
    fn emit(_: *NoopEmitter, _: u32, _: ft.FT_UInt, _: f32, _: usize) !void {}
};

const GlyphEmitter = struct {
    font: *Font,
    renderer: *Renderer,
    bounds: Rect,
    scale: f32,
    color: Color,
    clip: ?Rect,
    weight: Weight,

    fn emit(self: *GlyphEmitter, codepoint: u32, glyph_index: ft.FT_UInt, x: f32, line: usize) !void {
        if (codepoint == ' ' or codepoint == '\t') return;
        const image = try self.font.glyphImage(self.renderer, codepoint, glyph_index, self.weight);
        if (!image.visible) return;

        const baseline = self.bounds.y + self.font.ascender * self.scale + @as(f32, @floatFromInt(line)) * self.font.line_height * self.scale;
        const atlas_scale = 1.0 / @as(f32, @floatFromInt(atlas_size));
        try self.renderer.glyph(
            .{
                .x = self.bounds.x + x + @as(f32, @floatFromInt(image.bearing_x)) * self.scale,
                .y = baseline - @as(f32, @floatFromInt(image.bearing_y)) * self.scale,
                .w = @as(f32, @floatFromInt(image.width)) * self.scale,
                .h = @as(f32, @floatFromInt(image.height)) * self.scale,
            },
            .{
                .x = @as(f32, @floatFromInt(image.x)) * atlas_scale,
                .y = @as(f32, @floatFromInt(image.y)) * atlas_scale,
                .w = @as(f32, @floatFromInt(image.width)) * atlas_scale,
                .h = @as(f32, @floatFromInt(image.height)) * atlas_scale,
            },
            self.color,
            self.clip,
        );
    }
};

fn layoutText(
    allocator: std.mem.Allocator,
    text: []const u8,
    scale: f32,
    line_height: f32,
    max_width: ?f32,
    weight: Weight,
    metrics: anytype,
    emitter: anytype,
) !Size {
    if (text.len == 0) return .{ .w = 0, .h = 0 };

    var scalars: std.ArrayList(Scalar) = .empty;
    defer scalars.deinit(allocator);
    var offset: usize = 0;
    while (offset < text.len) {
        const codepoint = decodeNext(text, &offset);
        if (codepoint == '\n' or codepoint == '\r' or codepoint == ' ' or codepoint == '\t') {
            try scalars.append(allocator, .{ .codepoint = codepoint, .glyph_index = 0, .advance = 0 });
        } else {
            const glyph = try metrics.glyphMetrics(codepoint, weight);
            try scalars.append(allocator, .{ .codepoint = codepoint, .glyph_index = glyph.index, .advance = glyph.advance * scale });
        }
    }

    var current_width: f32 = 0;
    var widest: f32 = 0;
    var line: usize = 0;
    var pending_space = false;
    var index: usize = 0;
    const max = if (max_width) |width| (if (width > 0) width else null) else null;
    const space_metrics = try metrics.glyphMetrics(' ', weight);
    const space_advance = space_metrics.advance * scale;

    while (index < scalars.items.len) {
        const cp = scalars.items[index].codepoint;
        if (cp == '\n' or cp == '\r') {
            if (cp == '\r' and index + 1 < scalars.items.len and scalars.items[index + 1].codepoint == '\n') index += 1;
            widest = @max(widest, current_width);
            current_width = 0;
            pending_space = false;
            line += 1;
            index += 1;
            continue;
        }
        if (cp == ' ' or cp == '\t') {
            pending_space = current_width > 0;
            while (index < scalars.items.len and (scalars.items[index].codepoint == ' ' or scalars.items[index].codepoint == '\t')) : (index += 1) {}
            continue;
        }

        const word_start = index;
        while (index < scalars.items.len) : (index += 1) {
            const word_cp = scalars.items[index].codepoint;
            if (word_cp == '\n' or word_cp == '\r' or word_cp == ' ' or word_cp == '\t') break;
        }
        const word_end = index;
        var word_width: f32 = 0;
        var previous: ft.FT_UInt = 0;
        for (scalars.items[word_start..word_end]) |scalar| {
            word_width += metrics.kerning(previous, scalar.glyph_index) * scale + scalar.advance;
            previous = scalar.glyph_index;
        }

        const leading_space = if (pending_space and current_width > 0) space_advance else 0;
        if (max) |limit| {
            if (current_width > 0 and current_width + leading_space + word_width > limit) {
                widest = @max(widest, current_width);
                line += 1;
                current_width = 0;
            } else {
                current_width += leading_space;
            }
        } else {
            current_width += leading_space;
        }
        pending_space = false;

        previous = 0;
        for (scalars.items[word_start..word_end]) |scalar| {
            const kern = metrics.kerning(previous, scalar.glyph_index) * scale;
            const char_width = kern + scalar.advance;
            if (max) |limit| {
                if (current_width > 0 and current_width + char_width > limit) {
                    widest = @max(widest, current_width);
                    line += 1;
                    current_width = 0;
                    previous = 0;
                }
            }
            const actual_kern = metrics.kerning(previous, scalar.glyph_index) * scale;
            try emitter.emit(scalar.codepoint, scalar.glyph_index, current_width + actual_kern, line);
            current_width += actual_kern + scalar.advance;
            previous = scalar.glyph_index;
        }
        widest = @max(widest, current_width);
    }

    return .{ .w = @max(widest, current_width), .h = @as(f32, @floatFromInt(line + 1)) * line_height * scale };
}

fn decodeNext(text: []const u8, offset: *usize) u32 {
    const first = text[offset.*];
    if (first < 0x80) {
        offset.* += 1;
        return first;
    }
    const sequence_length = std.unicode.utf8ByteSequenceLength(first) catch {
        offset.* += 1;
        return std.unicode.replacement_character;
    };
    if (offset.* + sequence_length > text.len) {
        offset.* += 1;
        return std.unicode.replacement_character;
    }
    const sequence = text[offset.*..][0..sequence_length];
    const decoded = switch (sequence_length) {
        2 => std.unicode.utf8Decode2(.{ sequence[0], sequence[1] }),
        3 => std.unicode.utf8Decode3(.{ sequence[0], sequence[1], sequence[2] }),
        4 => std.unicode.utf8Decode4(.{ sequence[0], sequence[1], sequence[2], sequence[3] }),
        else => unreachable,
    } catch {
        offset.* += 1;
        return std.unicode.replacement_character;
    };
    offset.* += sequence_length;
    return decoded;
}

fn from26Dot6(value: anytype) f32 {
    return @as(f32, @floatFromInt(value)) / 64.0;
}

fn validateSize(size: f32) !void {
    if (!std.math.isFinite(size) or size <= 0) return error.InvalidSize;
}

const TestMetrics = struct {
    fn glyphMetrics(_: *TestMetrics, codepoint: u32, weight: Weight) !GlyphMetrics {
        return .{ .index = @intCast(codepoint), .advance = if (weight == .bold) 2 else 1 };
    }

    fn kerning(_: *TestMetrics, _: ft.FT_UInt, _: ft.FT_UInt) f32 {
        return 0;
    }
};

const TestRenderer = struct {
    flushes: usize = 0,

    fn flush(self: *TestRenderer) void {
        self.flushes += 1;
    }
};

test "word wrapping and explicit newlines produce expected dimensions" {
    var metrics = TestMetrics{};
    var emitter = NoopEmitter{};
    const wrapped = try layoutText(std.testing.allocator, "one two three", 1, 10, 7, .normal, &metrics, &emitter);
    try std.testing.expectEqual(@as(f32, 7), wrapped.w);
    try std.testing.expectEqual(@as(f32, 20), wrapped.h);

    const hard_wrapped = try layoutText(std.testing.allocator, "abcdefgh", 1, 10, 3, .normal, &metrics, &emitter);
    try std.testing.expectEqual(@as(f32, 3), hard_wrapped.w);
    try std.testing.expectEqual(@as(f32, 30), hard_wrapped.h);

    const explicit = try layoutText(std.testing.allocator, "a\nb", 1, 10, null, .normal, &metrics, &emitter);
    try std.testing.expectEqual(@as(f32, 20), explicit.h);
}

test "font weight separates atlas keys and carries distinct advances through layout" {
    try std.testing.expect(glyphCacheKey('a', .normal) != glyphCacheKey('a', .bold));

    var metrics = TestMetrics{};
    var emitter = NoopEmitter{};
    const regular = try layoutText(std.testing.allocator, "a", 1, 10, null, .normal, &metrics, &emitter);
    const bold = try layoutText(std.testing.allocator, "a", 1, 10, null, .bold, &metrics, &emitter);
    try std.testing.expectEqual(@as(f32, 1), regular.w);
    try std.testing.expectEqual(@as(f32, 2), bold.w);
}

test "atlas reuses the least recently used cell only after flushing pending glyphs" {
    var cache = AtlasCache.init(std.testing.allocator);
    defer cache.deinit();
    var renderer = TestRenderer{};

    for (0..atlas_capacity) |index| {
        const slot = try cache.reserve(&renderer);
        try cache.store(@intCast(index), slot, .{ .visible = true });
    }
    try std.testing.expect(cache.lookup(0) != null);

    const reused = try cache.reserve(&renderer);
    try std.testing.expectEqual(@as(usize, 1), renderer.flushes);
    try std.testing.expectEqual(@as(u16, 1), reused);
    try std.testing.expect(cache.lookup(0) != null);
    try std.testing.expect(cache.lookup(1) == null);
}
