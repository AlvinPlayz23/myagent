const std = @import("std");
const c = @cImport({
    @cInclude("ft2build.h");
    @cInclude("freetype/freetype.h");
    @cInclude("freetype/ftimage.h");
    @cInclude("hb.h");
    @cInclude("hb-ft.h");
    @cInclude("fribidi.h");
});
const ft = c;
const hb = c;
const bidi = c;
const render = @import("../render/renderer.zig");

pub const Rect = render.Rect;
pub const Color = render.Color;

const raster_size: u32 = 48;
const atlas_cell_size: u32 = 72;
const cells_per_axis = render.atlas_size / atlas_cell_size;
const atlas_capacity = cells_per_axis * cells_per_axis;
const color_cell_size: u32 = 64;
const color_cells_per_axis = render.atlas_size / color_cell_size;
const color_capacity = color_cells_per_axis * color_cells_per_axis;
const glyph_load_flags = ft.FT_LOAD_DEFAULT | ft.FT_LOAD_NO_BITMAP;
const color_glyph_load_flags = ft.FT_LOAD_DEFAULT | ft.FT_LOAD_COLOR;
const atlas_scale = 1.0 / @as(f32, @floatFromInt(render.atlas_size));
const default_emoji_path: [:0]const u8 = "/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf";

pub const Selection = struct { start: usize, end: usize };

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

const GlyphAtlas = struct {
    slots: [atlas_capacity]AtlasSlot = [_]AtlasSlot{.{}} ** atlas_capacity,
    indices: std.AutoHashMap(u32, u16),
    clock: u64 = 0,

    fn init(allocator: std.mem.Allocator) GlyphAtlas {
        return .{ .indices = std.AutoHashMap(u32, u16).init(allocator) };
    }

    fn deinit(self: *GlyphAtlas) void {
        self.indices.deinit();
    }

    fn lookup(self: *GlyphAtlas, key: u32) ?GlyphImage {
        const slot_index = self.indices.get(key) orelse return null;
        self.clock += 1;
        self.slots[slot_index].last_used = self.clock;
        return self.slots[slot_index].image;
    }

    fn reserve(self: *GlyphAtlas, renderer: *render.Renderer) u16 {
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

    fn store(self: *GlyphAtlas, key: u32, index: u16, image: GlyphImage) !void {
        self.clock += 1;
        try self.indices.put(key, index);
        self.slots[index] = .{ .key = key, .image = image, .last_used = self.clock, .occupied = true };
    }
};

const Face = struct {
    library: ft.FT_Library = null,
    face: ft.FT_Face = null,
    hb_font: ?*hb.hb_font_t = null,
    ascender: f32 = 0,
    line_height: f32 = 0,

    fn init(path: [:0]const u8) !Face {
        var self: Face = .{};
        errdefer self.deinit();
        if (ft.FT_Init_FreeType(&self.library) != 0) return error.FreeTypeInitFailed;
        if (ft.FT_New_Face(self.library, path, 0, &self.face) != 0) return error.FontLoadFailed;
        if (ft.FT_Set_Pixel_Sizes(self.face, 0, raster_size) != 0) {
            if (self.face.*.num_fixed_sizes <= 0) return error.FontSizeFailed;
            var best: c_int = 0;
            var best_delta: u32 = std.math.maxInt(u32);
            const strike_count: usize = @intCast(self.face.*.num_fixed_sizes);
            for (self.face.*.available_sizes[0..strike_count], 0..) |strike, index| {
                const ppem: u32 = @intCast(@max(@divTrunc(strike.y_ppem, 64), 0));
                const delta = if (ppem > raster_size) ppem - raster_size else raster_size - ppem;
                if (delta < best_delta) {
                    best = @intCast(index);
                    best_delta = delta;
                }
            }
            if (ft.FT_Select_Size(self.face, best) != 0) return error.FontSizeFailed;
        }

        self.ascender = from26Dot6(self.face.*.size.*.metrics.ascender);
        self.line_height = from26Dot6(self.face.*.size.*.metrics.height);
        if (self.line_height <= 0) {
            self.line_height = from26Dot6(self.face.*.size.*.metrics.ascender - self.face.*.size.*.metrics.descender);
        }
        self.hb_font = hb.hb_ft_font_create_referenced(self.face) orelse return error.HarfBuzzFontFailed;
        hb.hb_font_set_scale(self.hb_font, @intCast(raster_size * 64), @intCast(raster_size * 64));
        hb.hb_font_set_ppem(self.hb_font, raster_size, raster_size);
        return self;
    }

    fn deinit(self: *Face) void {
        if (self.hb_font) |font| hb.hb_font_destroy(font);
        if (self.face) |face| _ = ft.FT_Done_Face(face);
        if (self.library) |library| _ = ft.FT_Done_FreeType(library);
        self.* = .{};
    }

    fn glyphIndex(self: *const Face, codepoint: u32) u32 {
        return ft.FT_Get_Char_Index(self.face, @intCast(codepoint));
    }
};

const Scalar = struct {
    codepoint: u32,
    byte_start: usize,
    byte_end: usize,
    level: bidi.FriBidiLevel = 0,
    visual_index: usize = 0,
    face_index: u8 = 0,
};

const Run = struct {
    start: usize,
    end: usize,
    level: bidi.FriBidiLevel,
    face_index: u8,
    visual_start: usize,
};

const Glyph = struct {
    index: u32,
    cluster: usize,
    face_index: u8,
    x: f32,
    y_offset: f32,
};

const Cluster = struct {
    byte_start: usize,
    byte_end: usize,
    x_start: f32,
    x_end: f32,
    rtl: bool,
};

const Layout = struct {
    allocator: std.mem.Allocator,
    glyphs: std.ArrayList(Glyph) = .empty,
    clusters: std.ArrayList(Cluster) = .empty,
    width: f32 = 0,

    fn deinit(self: *Layout) void {
        self.glyphs.deinit(self.allocator);
        self.clusters.deinit(self.allocator);
    }
};

const ColorGlyph = struct {
    x: u32,
    y: u32,
    width: u32,
    height: u32,
    bearing_x: i32,
    bearing_y: i32,
};

const ColorSlot = struct {
    key: u64 = 0,
    image: ColorGlyph = undefined,
    last_used: u64 = 0,
    occupied: bool = false,
};

const ColorBitmap = struct {
    pixels: []u8,
    width: u32,
    height: u32,
    bearing_x: i32,
    bearing_y: i32,

    fn deinit(self: *ColorBitmap, allocator: std.mem.Allocator) void {
        allocator.free(self.pixels);
    }
};

/// Keep one shaped text object paired with a renderer for its glyph-atlas lifetime.
pub const Text = struct {
    allocator: std.mem.Allocator,
    regular: Face,
    outline_fallback: ?Face,
    emoji: ?Face,
    glyph_atlas: GlyphAtlas,
    color_glyphs: std.AutoHashMap(u64, u16),
    color_slots: [color_capacity]ColorSlot = [_]ColorSlot{.{}} ** color_capacity,
    color_clock: u64 = 0,

    pub fn init(allocator: std.mem.Allocator, regular_path: [:0]const u8, emoji_path: ?[:0]const u8) !Text {
        return initWithFallback(allocator, regular_path, null, emoji_path);
    }

    pub fn initWithFallback(
        allocator: std.mem.Allocator,
        regular_path: [:0]const u8,
        fallback_path: ?[:0]const u8,
        emoji_path: ?[:0]const u8,
    ) !Text {
        var regular = try Face.init(regular_path);
        errdefer regular.deinit();
        var outline: ?Face = if (fallback_path) |path| try Face.init(path) else null;
        errdefer if (outline) |*face| face.deinit();
        const selected_emoji_path = emoji_path orelse if (fileExists(default_emoji_path)) default_emoji_path else null;
        const emoji: ?Face = if (selected_emoji_path) |path| try Face.init(path) else null;
        return .{
            .allocator = allocator,
            .regular = regular,
            .outline_fallback = outline,
            .emoji = emoji,
            .glyph_atlas = GlyphAtlas.init(allocator),
            .color_glyphs = std.AutoHashMap(u64, ColorGlyph).init(allocator),
        };
    }

    pub fn deinit(self: *Text) void {
        self.color_glyphs.deinit();
        self.glyph_atlas.deinit();
        if (self.emoji) |*face| face.deinit();
        if (self.outline_fallback) |*face| face.deinit();
        self.regular.deinit();
        self.* = undefined;
    }

    pub fn measure(self: *Text, line: []const u8, size: f32) !f32 {
        try validateSize(size);
        var layout = try self.shapeLine(line);
        defer layout.deinit();
        return layout.width * size / @as(f32, @floatFromInt(raster_size));
    }

    pub fn draw(
        self: *Text,
        renderer: *render.Renderer,
        line: []const u8,
        bounds: Rect,
        size: f32,
        color: Color,
        clip: ?Rect,
    ) !void {
        try validateSize(size);
        var layout = try self.shapeLine(line);
        defer layout.deinit();
        const scale = size / @as(f32, @floatFromInt(raster_size));
        const baseline = bounds.y + self.regular.ascender * scale;

        for (layout.glyphs.items) |glyph| {
            if (glyph.face_index == 1) {
                _ = try self.drawColorGlyph(renderer, glyph, bounds.x, baseline, scale, clip);
                continue;
            }
            const face = self.faceFor(glyph.face_index);
            const key = glyphCacheKey(glyph.face_index, glyph.index);
            try self.drawMonochromeGlyph(renderer, face.face, glyph.index, key, bounds.x + glyph.x * scale, baseline - glyph.y_offset * scale, scale, color, clip);
        }
    }

    pub fn caretAt(self: *Text, line: []const u8, size: f32, x: f32) !usize {
        try validateSize(size);
        var layout = try self.shapeLine(line);
        defer layout.deinit();
        return caretForLayout(layout, line.len, size / @as(f32, @floatFromInt(raster_size)), x);
    }

    pub fn hitTest(self: *Text, line: []const u8, size: f32, x: f32, y: f32) !usize {
        _ = y;
        return self.caretAt(line, size, x);
    }

    /// Maps a logical UTF-8 byte boundary to its position in the visual line.
    pub fn caretX(self: *Text, line: []const u8, size: f32, offset: usize) !f32 {
        try validateSize(size);
        var layout = try self.shapeLine(line);
        defer layout.deinit();
        const scale = size / @as(f32, @floatFromInt(raster_size));
        const point = @min(offset, line.len);
        var trailing: ?f32 = null;
        for (layout.clusters.items) |cluster| {
            const leading = if (cluster.rtl) cluster.x_end else cluster.x_start;
            const end = if (cluster.rtl) cluster.x_start else cluster.x_end;
            if (point >= cluster.byte_start and point < cluster.byte_end) {
                const length = scalarCount(line[cluster.byte_start..cluster.byte_end]);
                const progress = scalarCount(line[cluster.byte_start..point]);
                const fraction = @as(f32, @floatFromInt(progress)) / @as(f32, @floatFromInt(@max(1, length)));
                return (leading + (end - leading) * fraction) * scale;
            }
            if (point == cluster.byte_end) trailing = end;
        }
        return (trailing orelse layout.width) * scale;
    }

    pub fn selectionRects(self: *Text, line: []const u8, selection: Selection, size: f32) ![]Rect {
        try validateSize(size);
        var layout = try self.shapeLine(line);
        defer layout.deinit();
        var result: std.ArrayList(Rect) = .empty;
        errdefer result.deinit(self.allocator);

        const start = @min(selection.start, selection.end);
        const end = @min(@max(selection.start, selection.end), line.len);
        const scale = size / @as(f32, @floatFromInt(raster_size));
        for (layout.clusters.items) |cluster| {
            if (cluster.byte_start >= end or cluster.byte_end <= start) continue;
            const x = cluster.x_start * scale;
            const width = (cluster.x_end - cluster.x_start) * scale;
            if (width <= 0) continue;
            if (result.items.len > 0 and @abs((result.items[result.items.len - 1].x + result.items[result.items.len - 1].w) - x) < 0.01) {
                result.items[result.items.len - 1].w += width;
            } else {
                try result.append(self.allocator, .{ .x = x, .y = 0, .w = width, .h = size });
            }
        }
        return result.toOwnedSlice(self.allocator);
    }

    fn faceFor(self: *const Text, index: u8) Face {
        return switch (index) {
            0 => self.regular,
            1 => self.emoji.?,
            2 => self.outline_fallback.?,
            else => unreachable,
        };
    }

    fn shapeLine(self: *Text, line: []const u8) !Layout {
        var result = Layout{ .allocator = self.allocator };
        errdefer result.deinit();
        if (line.len == 0) return result;

        var scalars: std.ArrayList(Scalar) = .empty;
        defer scalars.deinit(self.allocator);
        var codepoints: std.ArrayList(bidi.FriBidiChar) = .empty;
        defer codepoints.deinit(self.allocator);
        var offset: usize = 0;
        while (offset < line.len) {
            const start = offset;
            const codepoint = decodeUtf8(line, &offset);
            const regular_glyph = self.regular.glyphIndex(codepoint);
            const emoji_glyph = if (self.emoji) |face| face.glyphIndex(codepoint) else 0;
            const prefer_emoji = self.emoji != null and isEmojiPresentation(codepoint) and emoji_glyph != 0;
            const has_outline = if (self.outline_fallback) |face| face.glyphIndex(codepoint) != 0 else false;
            const keep_emoji = scalars.items.len > 0 and scalars.items[scalars.items.len - 1].face_index == 1 and
                (codepoint == 0x200d or codepoint == 0xfe0f or codepoint == 0xfe0e);
            const face_index: u8 = if (prefer_emoji or keep_emoji)
                1
            else if (regular_glyph != 0)
                0
            else if (has_outline)
                2
            else if (emoji_glyph != 0)
                1
            else
                0;
            try scalars.append(self.allocator, .{
                .codepoint = codepoint,
                .byte_start = start,
                .byte_end = offset,
                .face_index = face_index,
            });
            try codepoints.append(self.allocator, @intCast(codepoint));
        }

        const count = scalars.items.len;
        const logical_to_visual = try self.allocator.alloc(bidi.FriBidiStrIndex, count);
        defer self.allocator.free(logical_to_visual);
        const visual_to_logical = try self.allocator.alloc(bidi.FriBidiStrIndex, count);
        defer self.allocator.free(visual_to_logical);
        const visual = try self.allocator.alloc(bidi.FriBidiChar, count);
        defer self.allocator.free(visual);
        const levels = try self.allocator.alloc(bidi.FriBidiLevel, count);
        defer self.allocator.free(levels);
        var paragraph: bidi.FriBidiParType = bidi.FRIBIDI_PAR_ON;
        if (bidi.fribidi_log2vis(
            codepoints.items.ptr,
            @intCast(count),
            &paragraph,
            visual.ptr,
            logical_to_visual.ptr,
            visual_to_logical.ptr,
            levels.ptr,
        ) == 0) return error.BidiResolutionFailed;

        var runs: std.ArrayList(Run) = .empty;
        defer runs.deinit(self.allocator);
        var start: usize = 0;
        while (start < count) {
            const level = levels[start];
            const face_index = scalars.items[start].face_index;
            var end = start + 1;
            var visual_start: usize = @intCast(logical_to_visual[start]);
            while (end < count and levels[end] == level and scalars.items[end].face_index == face_index) : (end += 1) {
                visual_start = @min(visual_start, @as(usize, @intCast(logical_to_visual[end])));
            }
            try runs.append(self.allocator, .{
                .start = start,
                .end = end,
                .level = level,
                .face_index = face_index,
                .visual_start = visual_start,
            });
            start = end;
        }
        sortRuns(runs.items);

        for (runs.items) |run| try self.shapeRun(&result, line, scalars.items, run);
        return result;
    }

    fn shapeRun(self: *Text, layout: *Layout, line: []const u8, scalars: []const Scalar, run: Run) !void {
        const buffer = hb.hb_buffer_create() orelse return error.HarfBuzzBufferFailed;
        defer hb.hb_buffer_destroy(buffer);
        hb.hb_buffer_set_cluster_level(buffer, hb.HB_BUFFER_CLUSTER_LEVEL_MONOTONE_GRAPHEMES);
        hb.hb_buffer_set_direction(buffer, if (@mod(run.level, 2) == 1) hb.HB_DIRECTION_RTL else hb.HB_DIRECTION_LTR);
        const run_byte_start = scalars[run.start].byte_start;
        const run_byte_end = scalars[run.end - 1].byte_end;
        hb.hb_buffer_add_utf8(
            buffer,
            line.ptr,
            @intCast(line.len),
            @intCast(run_byte_start),
            @intCast(run_byte_end - run_byte_start),
        );
        hb.hb_buffer_guess_segment_properties(buffer);
        const face = self.faceFor(run.face_index);
        hb.hb_shape(face.hb_font, buffer, null, 0);

        var glyph_count: c_uint = 0;
        const infos = hb.hb_buffer_get_glyph_infos(buffer, &glyph_count);
        const positions = hb.hb_buffer_get_glyph_positions(buffer, &glyph_count);
        if (infos == null or positions == null) return error.HarfBuzzShapeFailed;

        var pen: f32 = 0;
        var glyph_offset: usize = 0;
        while (glyph_offset < glyph_count) {
            const cluster_start: usize = @intCast(infos[glyph_offset].cluster);
            const group_start = pen;
            var group_end = glyph_offset;
            var cluster_advance: f32 = 0;
            while (group_end < glyph_count and infos[group_end].cluster == infos[glyph_offset].cluster) : (group_end += 1) {
                cluster_advance += @abs(from26Dot6(positions[group_end].x_advance));
            }
            const cluster_end = clusterEnd(infos, glyph_count, cluster_start, run_byte_end);
            const rtl = @mod(run.level, 2) == 1;
            try layout.clusters.append(self.allocator, .{
                .byte_start = cluster_start,
                .byte_end = cluster_end,
                .x_start = layout.width + group_start,
                .x_end = layout.width + group_start + cluster_advance,
                .rtl = rtl,
            });

            for (glyph_offset..group_end) |index| {
                const x_offset = from26Dot6(positions[index].x_offset);
                try layout.glyphs.append(self.allocator, .{
                    .index = infos[index].codepoint,
                    .cluster = @intCast(infos[index].cluster),
                    .face_index = run.face_index,
                    .x = layout.width + pen + x_offset,
                    .y_offset = from26Dot6(positions[index].y_offset),
                });
                pen += @abs(from26Dot6(positions[index].x_advance));
            }
            glyph_offset = group_end;
        }
        layout.width += pen;
    }

    fn drawMonochromeGlyph(
        self: *Text,
        renderer: *render.Renderer,
        face: ft.FT_Face,
        glyph_index: u32,
        key: u32,
        x: f32,
        baseline: f32,
        scale: f32,
        color: Color,
        clip: ?Rect,
    ) !void {
        const image = self.glyph_atlas.lookup(key) orelse try self.rasterMonochrome(renderer, face, glyph_index, key);
        if (!image.visible) return;
        try renderer.glyph(
            .{
                .x = x + @as(f32, @floatFromInt(image.bearing_x)) * scale,
                .y = baseline - @as(f32, @floatFromInt(image.bearing_y)) * scale,
                .w = @as(f32, @floatFromInt(image.width)) * scale,
                .h = @as(f32, @floatFromInt(image.height)) * scale,
            },
            .{
                .x = @as(f32, @floatFromInt(image.x)) * atlas_scale,
                .y = @as(f32, @floatFromInt(image.y)) * atlas_scale,
                .w = @as(f32, @floatFromInt(image.width)) * atlas_scale,
                .h = @as(f32, @floatFromInt(image.height)) * atlas_scale,
            },
            color,
            clip,
        );
    }

    fn rasterMonochrome(self: *Text, renderer: *render.Renderer, face: ft.FT_Face, glyph_index: u32, key: u32) !GlyphImage {
        const slot_index = self.glyph_atlas.reserve(renderer);
        if (ft.FT_Load_Glyph(face, glyph_index, glyph_load_flags) != 0) return error.GlyphLoadFailed;
        const slot = face.*.glyph orelse return error.GlyphLoadFailed;
        if (ft.FT_Render_Glyph(slot, ft.FT_RENDER_MODE_SDF) != 0) return error.GlyphRenderFailed;
        const bitmap = slot.*.bitmap;
        var image = GlyphImage{ .bearing_x = slot.*.bitmap_left, .bearing_y = slot.*.bitmap_top };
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
        try self.glyph_atlas.store(key, slot_index, image);
        return image;
    }

    fn drawColorGlyph(
        self: *Text,
        renderer: *render.Renderer,
        glyph: Glyph,
        origin_x: f32,
        baseline: f32,
        scale: f32,
        clip: ?Rect,
    ) !bool {
        const emoji_face = &(self.emoji orelse return false);
        const key = (@as(u64, glyph.face_index) << 32) | glyph.index;
        var image: ?ColorGlyph = null;
        if (self.color_glyphs.get(key)) |slot_index| {
            self.color_clock += 1;
            self.color_slots[slot_index].last_used = self.color_clock;
            image = self.color_slots[slot_index].image;
        } else {
            var bitmap = (try rasterColorGlyph(self.allocator, emoji_face.face, glyph.index)) orelse return false;
            defer bitmap.deinit(self.allocator);
            if (bitmap.width > color_cell_size or bitmap.height > color_cell_size) return error.ColorGlyphTooLarge;
            const slot_index = self.reserveColor(renderer);
            const location = .{
                .x = (@as(u32, slot_index) % color_cells_per_axis) * color_cell_size,
                .y = (@as(u32, slot_index) / color_cells_per_axis) * color_cell_size,
            };
            renderer.uploadColorGlyph(location.x, location.y, bitmap.width, bitmap.height, bitmap.pixels);
            image = .{
                .x = location.x,
                .y = location.y,
                .width = bitmap.width,
                .height = bitmap.height,
                .bearing_x = bitmap.bearing_x,
                .bearing_y = bitmap.bearing_y,
            };
            self.color_clock += 1;
            try self.color_glyphs.put(key, slot_index);
            self.color_slots[slot_index] = .{ .key = key, .image = image.?, .last_used = self.color_clock, .occupied = true };
        }
        const atlas_glyph = image.?;
        try renderer.colorGlyph(
            .{
                .x = origin_x + glyph.x * scale + @as(f32, @floatFromInt(atlas_glyph.bearing_x)) * scale,
                .y = baseline - glyph.y_offset * scale - @as(f32, @floatFromInt(atlas_glyph.bearing_y)) * scale,
                .w = @as(f32, @floatFromInt(atlas_glyph.width)) * scale,
                .h = @as(f32, @floatFromInt(atlas_glyph.height)) * scale,
            },
            .{
                .x = @as(f32, @floatFromInt(atlas_glyph.x)) * atlas_scale,
                .y = @as(f32, @floatFromInt(atlas_glyph.y)) * atlas_scale,
                .w = @as(f32, @floatFromInt(atlas_glyph.width)) * atlas_scale,
                .h = @as(f32, @floatFromInt(atlas_glyph.height)) * atlas_scale,
            },
            clip,
        );
        return true;
    }

    fn reserveColor(self: *Text, renderer: *render.Renderer) u16 {
        for (&self.color_slots, 0..) |*slot, index| {
            if (!slot.occupied) return @intCast(index);
        }

        renderer.flush();
        var oldest: usize = 0;
        for (self.color_slots[1..], 1..) |slot, index| {
            if (slot.last_used < self.color_slots[oldest].last_used) oldest = index;
        }
        _ = self.color_glyphs.remove(self.color_slots[oldest].key);
        self.color_slots[oldest].occupied = false;
        return @intCast(oldest);
    }
};

fn rasterColorGlyph(allocator: std.mem.Allocator, face: ft.FT_Face, glyph_index: u32) !?ColorBitmap {
    if (ft.FT_Load_Glyph(face, glyph_index, color_glyph_load_flags) != 0) return error.GlyphLoadFailed;
    const slot = face.*.glyph orelse return error.GlyphLoadFailed;
    if (slot.*.format != ft.FT_GLYPH_FORMAT_BITMAP and ft.FT_Render_Glyph(slot, ft.FT_RENDER_MODE_NORMAL) != 0) return null;
    const bitmap = slot.*.bitmap;
    if (bitmap.pixel_mode != ft.FT_PIXEL_MODE_BGRA or bitmap.width == 0 or bitmap.rows == 0) return null;
    const source_width: usize = @intCast(bitmap.width);
    const source_height: usize = @intCast(bitmap.rows);
    const pitch: isize = @intCast(bitmap.pitch);
    const abs_pitch: usize = @intCast(if (pitch < 0) -pitch else pitch);
    if (abs_pitch < source_width * 4) return error.InvalidGlyphPitch;
    const source = bitmap.buffer orelse return error.GlyphRenderFailed;
    const ppem = @max(face.*.size.*.metrics.y_ppem, 1);
    const source_max = @max(source_width, source_height);
    const shrink = @min(
        @as(f32, @floatFromInt(raster_size)) / @as(f32, @floatFromInt(ppem)),
        @as(f32, @floatFromInt(color_cell_size)) / @as(f32, @floatFromInt(source_max)),
    );
    const width: usize = @max(1, @as(usize, @intFromFloat(@ceil(@as(f32, @floatFromInt(source_width)) * shrink))));
    const height: usize = @max(1, @as(usize, @intFromFloat(@ceil(@as(f32, @floatFromInt(source_height)) * shrink))));
    const pixels = try allocator.alloc(u8, width * height * 4);
    errdefer allocator.free(pixels);

    for (0..height) |y| {
        const source_y = @min(@as(usize, @intFromFloat(@floor((@as(f32, @floatFromInt(y)) + 0.5) / shrink))), source_height - 1);
        const row = if (pitch < 0) source + (source_height - 1 - source_y) * abs_pitch else source + source_y * abs_pitch;
        for (0..width) |x| {
            const source_x = @min(@as(usize, @intFromFloat(@floor((@as(f32, @floatFromInt(x)) + 0.5) / shrink))), source_width - 1);
            const src = row + source_x * 4;
            const dst = (y * width + x) * 4;
            pixels[dst] = src[2];
            pixels[dst + 1] = src[1];
            pixels[dst + 2] = src[0];
            pixels[dst + 3] = src[3];
        }
    }
    return .{
        .pixels = pixels,
        .width = @intCast(width),
        .height = @intCast(height),
        .bearing_x = @intFromFloat(@as(f32, @floatFromInt(slot.*.bitmap_left)) * shrink),
        .bearing_y = @intFromFloat(@as(f32, @floatFromInt(slot.*.bitmap_top)) * shrink),
    };
}

fn scalarCount(bytes: []const u8) usize {
    var result: usize = 0;
    for (bytes) |byte| {
        if (byte & 0xc0 != 0x80) result += 1;
    }
    return result;
}

fn caretForLayout(layout: Layout, line_length: usize, scale: f32, x: f32) usize {
    if (layout.clusters.items.len == 0) return 0;
    const first = layout.clusters.items[0];
    if (x <= first.x_start * scale) return if (first.rtl) first.byte_end else first.byte_start;
    for (layout.clusters.items) |cluster| {
        const midpoint = (cluster.x_start + cluster.x_end) * 0.5 * scale;
        if (x <= midpoint) return if (cluster.rtl) cluster.byte_end else cluster.byte_start;
        if (x <= cluster.x_end * scale) return if (cluster.rtl) cluster.byte_start else cluster.byte_end;
    }
    const last = layout.clusters.items[layout.clusters.items.len - 1];
    return @min(if (last.rtl) last.byte_start else last.byte_end, line_length);
}

fn clusterEnd(infos: [*c]const hb.hb_glyph_info_t, glyph_count: c_uint, start: usize, run_end: usize) usize {
    var end = run_end;
    for (0..glyph_count) |index| {
        const candidate: usize = @intCast(infos[index].cluster);
        if (candidate > start) end = @min(end, candidate);
    }
    return end;
}

fn sortRuns(runs: []Run) void {
    for (1..runs.len) |index| {
        const value = runs[index];
        var at = index;
        while (at > 0 and runs[at - 1].visual_start > value.visual_start) : (at -= 1) runs[at] = runs[at - 1];
        runs[at] = value;
    }
}

fn decodeUtf8(bytes: []const u8, offset: *usize) u32 {
    const start = offset.*;
    const length = std.unicode.utf8ByteSequenceLength(bytes[start]) catch {
        offset.* += 1;
        return 0xfffd;
    };
    const count: usize = length;
    if (start + count > bytes.len) {
        offset.* += 1;
        return 0xfffd;
    }
    const codepoint = std.unicode.utf8Decode(bytes[start .. start + count]) catch {
        offset.* += 1;
        return 0xfffd;
    };
    offset.* += count;
    return codepoint;
}

fn glyphCacheKey(face_index: u8, glyph_index: u32) u32 {
    return 0x80000000 | (@as(u32, face_index) << 24) | (glyph_index & 0x00ffffff);
}

fn isEmojiPresentation(codepoint: u32) bool {
    return (codepoint >= 0x1f000 and codepoint <= 0x1faff) or
        (codepoint >= 0x2600 and codepoint <= 0x27ff) or
        (codepoint >= 0x2300 and codepoint <= 0x23ff);
}

fn from26Dot6(value: anytype) f32 {
    return @as(f32, @floatFromInt(value)) / 64.0;
}

fn validateSize(size: f32) !void {
    if (!std.math.isFinite(size) or size <= 0 or size > 512) return error.InvalidFontSize;
}

fn fileExists(path: [:0]const u8) bool {
    var file = std.fs.cwd().openFile(path, .{}) catch return false;
    file.close();
    return true;
}

fn testFontPath() ?[:0]const u8 {
    const paths = [_][:0]const u8{
        "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
        "/usr/share/fonts/truetype/freefont/FreeSans.ttf",
        "/usr/share/fonts/truetype/liberation2/LiberationSans-Regular.ttf",
    };
    for (paths) |path| if (fileExists(path)) return path;
    return null;
}

test "HarfBuzz shapes mixed bidi text with visual runs and logical UTF-8 clusters" {
    const path = testFontPath() orelse return error.SkipZigTest;
    var shaped = try Text.init(std.testing.allocator, path, null);
    defer shaped.deinit();

    const line = "abc אבג";
    var layout = try shaped.shapeLine(line);
    defer layout.deinit();
    try std.testing.expect(layout.glyphs.items.len >= 6);
    try std.testing.expect(layout.width > 0);

    var rtl_clusters: std.ArrayList(Cluster) = .empty;
    defer rtl_clusters.deinit(std.testing.allocator);
    for (layout.clusters.items) |cluster| {
        if (cluster.byte_start >= 4 and cluster.byte_start < line.len) try rtl_clusters.append(std.testing.allocator, cluster);
    }
    try std.testing.expect(rtl_clusters.items.len >= 3);
    for (1..rtl_clusters.items.len) |index| {
        try std.testing.expect(rtl_clusters.items[index - 1].byte_start > rtl_clusters.items[index].byte_start);
    }

    const caret = try shaped.caretAt(line, 18, layout.width * 0.5 * 18 / @as(f32, @floatFromInt(raster_size)));
    try std.testing.expect(caret <= line.len);
    try std.testing.expect(isUtf8Boundary(line, caret));
    const rects = try shaped.selectionRects(line, .{ .start = 4, .end = line.len }, 18);
    defer std.testing.allocator.free(rects);
    try std.testing.expect(rects.len > 0);
}

test "ligature and combining clusters retain their complete UTF-8 byte ranges" {
    const path = testFontPath() orelse return error.SkipZigTest;
    var shaped = try Text.init(std.testing.allocator, path, null);
    defer shaped.deinit();

    var ligature = try shaped.shapeLine("office");
    defer ligature.deinit();
    var covers_ffi = false;
    for (ligature.clusters.items) |cluster| {
        if (cluster.byte_start == 1 and cluster.byte_end == 4) covers_ffi = true;
    }
    try std.testing.expect(covers_ffi);

    var combining = try shaped.shapeLine("a\u{301}b");
    defer combining.deinit();
    var covers_combining_mark = false;
    for (combining.clusters.items) |cluster| {
        if (cluster.byte_start == 0 and cluster.byte_end == 3) covers_combining_mark = true;
    }
    try std.testing.expect(covers_combining_mark);
}

test "Noto color emoji fallback returns BGRA glyphs converted for the color atlas" {
    const path = testFontPath() orelse return error.SkipZigTest;
    if (!fileExists(default_emoji_path)) return error.SkipZigTest;
    var shaped = try Text.init(std.testing.allocator, path, default_emoji_path);
    defer shaped.deinit();

    var layout = try shaped.shapeLine("😀");
    defer layout.deinit();
    try std.testing.expect(layout.glyphs.items.len > 0);
    try std.testing.expectEqual(@as(u8, 1), layout.glyphs.items[0].face_index);
    var bitmap = (try rasterColorGlyph(std.testing.allocator, shaped.emoji.?.face, layout.glyphs.items[0].index)) orelse return error.ExpectedColorEmoji;
    defer bitmap.deinit(std.testing.allocator);
    try std.testing.expect(bitmap.width > 0 and bitmap.height > 0);
    try std.testing.expect(bitmap.pixels.len == @as(usize, bitmap.width) * bitmap.height * 4);
    try std.testing.expect(isUtf8Boundary("😀", layout.clusters.items[0].byte_end));
}

fn isUtf8Boundary(text: []const u8, index: usize) bool {
    return index == 0 or index == text.len or (index < text.len and text[index] & 0xc0 != 0x80);
}

test "outline fallback shapes missing Arabic glyphs and places a visual caret" {
    const lato: [:0]const u8 = "/usr/share/fonts/truetype/lato/Lato-Regular.ttf";
    const dejavu: [:0]const u8 = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf";
    if (!fileExists(lato) or !fileExists(dejavu)) return error.SkipZigTest;
    const allocator = std.testing.allocator;
    var text = try Text.initWithFallback(allocator, lato, dejavu, null);
    defer text.deinit();
    const line = "المسار";
    var layout = try text.shapeLine(line);
    defer layout.deinit();
    try std.testing.expect(layout.glyphs.items.len > 0);
    for (layout.glyphs.items) |glyph| {
        try std.testing.expectEqual(@as(u8, 2), glyph.face_index);
        try std.testing.expect(glyph.index != 0);
    }
    const width = try text.measure(line, 18);
    try std.testing.expectApproxEqAbs(width, try text.caretX(line, 18, 0), 0.001);
    try std.testing.expectApproxEqAbs(@as(f32, 0), try text.caretX(line, 18, line.len), 0.001);
}
