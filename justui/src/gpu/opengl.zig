const std = @import("std");
const instance = @import("instance.zig");

const gl = @cImport({
    @cDefine("GL_GLEXT_PROTOTYPES", "1");
    @cInclude("GL/gl.h");
    @cInclude("GL/glext.h");
});

const Instance = instance.Instance;
const atlas_size = instance.atlas_size;
const color_atlas_size = instance.color_atlas_size;

const vertex_shader_source =
    \\#version 330 core
    \\layout(location = 0) in vec2 a_corner;
    \\layout(location = 1) in vec4 a_bounds;
    \\layout(location = 2) in vec4 a_uv_rect;
    \\layout(location = 3) in vec2 a_shape_origin;
    \\layout(location = 4) in vec2 a_size;
    \\layout(location = 5) in vec4 a_color;
    \\layout(location = 6) in vec4 a_clip;
    \\layout(location = 7) in vec4 a_params;
    \\layout(location = 8) in vec4 a_border_color;
    \\layout(location = 9) in vec4 a_shadow_color;
    \\layout(location = 10) in vec2 a_triangle_a;
    \\layout(location = 11) in vec2 a_triangle_b;
    \\layout(location = 12) in vec2 a_triangle_c;
    \\layout(location = 13) in float a_mode;
    \\uniform vec2 u_viewport;
    \\out vec2 v_uv;
    \\out vec2 v_local;
    \\out vec2 v_position;
    \\flat out vec4 v_color;
    \\flat out vec4 v_clip;
    \\flat out vec2 v_size;
    \\flat out vec4 v_params;
    \\flat out vec4 v_border_color;
    \\flat out vec4 v_shadow_color;
    \\flat out int v_mode;
    \\void main() {
    \\    vec2 position = a_bounds.xy + a_corner * a_bounds.zw;
    \\    if (a_mode > 2.5 && a_mode < 3.5) {
    \\        int vertex = gl_VertexID % 6;
    \\        if (vertex == 0 || vertex == 3) position = a_triangle_a;
    \\        else if (vertex == 1) position = a_triangle_b;
    \\        else position = a_triangle_c;
    \\    }
    \\    vec2 p = vec2(2.0 * position.x / u_viewport.x - 1.0,
    \\                  1.0 - 2.0 * position.y / u_viewport.y);
    \\    gl_Position = vec4(p, 0.0, 1.0);
    \\    v_uv = a_uv_rect.xy + a_corner * a_uv_rect.zw;
    \\    v_local = position - a_shape_origin;
    \\    v_position = position;
    \\    v_color = a_color;
    \\    v_clip = a_clip;
    \\    v_size = a_size;
    \\    v_params = a_params;
    \\    v_border_color = a_border_color;
    \\    v_shadow_color = a_shadow_color;
    \\    v_mode = int(a_mode + 0.5);
    \\}
;

const fragment_shader_source =
    \\#version 330 core
    \\in vec2 v_uv;
    \\in vec2 v_local;
    \\in vec2 v_position;
    \\flat in vec4 v_color;
    \\flat in vec4 v_clip;
    \\flat in vec2 v_size;
    \\flat in vec4 v_params;
    \\flat in vec4 v_border_color;
    \\flat in vec4 v_shadow_color;
    \\flat in int v_mode;
    \\uniform sampler2D u_atlas;
    \\uniform sampler2D u_image;
    \\uniform sampler2D u_color_atlas;
    \\out vec4 frag_color;
    \\float rounded_box_sdf(vec2 p, vec2 size, float radius) {
    \\    vec2 q = abs(p - size * 0.5) - (size * 0.5 - vec2(radius));
    \\    return length(max(q, vec2(0.0))) + min(max(q.x, q.y), 0.0) - radius;
    \\}
    \\void main() {
    \\    if (v_position.x < v_clip.x || v_position.y < v_clip.y ||
    \\        v_position.x > v_clip.x + v_clip.z || v_position.y > v_clip.y + v_clip.w) discard;
    \\    if (v_mode == 1) {
    \\        float distance_value = texture(u_atlas, vec2(v_uv.x, 1.0 - v_uv.y)).r;
    \\        float width = max(fwidth(distance_value), 0.0001);
    \\        float coverage = smoothstep(0.5 - width, 0.5 + width, distance_value);
    \\        frag_color = vec4(v_color.rgb, v_color.a * coverage);
    \\    } else if (v_mode == 2) {
    \\        frag_color = texture(u_image, vec2(v_uv.x, 1.0 - v_uv.y)) * v_color;
    \\    } else if (v_mode == 5) {
    \\        frag_color = texture(u_color_atlas, vec2(v_uv.x, 1.0 - v_uv.y)) * v_color;
    \\    } else if (v_mode == 4) {
    \\        float radius = clamp(v_params.x, 0.0, min(v_size.x, v_size.y) * 0.5);
    \\        float d = rounded_box_sdf(v_local, v_size, radius);
    \\        float edge = max(fwidth(d), 0.0001);
    \\        float softness = max(v_params.z, edge);
    \\        float outside = max(d, 0.0);
    \\        float coverage = d <= 0.0 ? 1.0 : exp(-2.0 * outside * outside / (softness * softness));
    \\        frag_color = vec4(v_shadow_color.rgb, v_shadow_color.a * coverage);
    \\    } else if (v_mode == 0) {
    \\        float radius = clamp(v_params.x, 0.0, min(v_size.x, v_size.y) * 0.5);
    \\        float d = rounded_box_sdf(v_local, v_size, radius);
    \\        float edge = max(fwidth(d), 0.0001);
    \\        float coverage = 1.0 - smoothstep(-edge, edge, d);
    \\        float border = v_params.y > 0.0 ? smoothstep(-v_params.y - edge, -v_params.y + edge, d) : 0.0;
    \\        vec4 fill = mix(v_color, v_border_color, border);
    \\        frag_color = vec4(fill.rgb, fill.a * coverage);
    \\    } else {
    \\        frag_color = v_color;
    \\    }
    \\}
;

pub const Backend = struct {
    allocator: std.mem.Allocator,
    program: gl.GLuint = 0,
    vao: gl.GLuint = 0,
    quad_vbo: gl.GLuint = 0,
    instance_vbo: gl.GLuint = 0,
    atlas_texture: gl.GLuint = 0,
    color_atlas_texture: gl.GLuint = 0,
    image_texture: gl.GLuint = 0,
    viewport_uniform: gl.GLint = -1,
    atlas_uniform: gl.GLint = -1,
    color_atlas_uniform: gl.GLint = -1,
    image_uniform: gl.GLint = -1,
    upload_scratch: []u8 = &.{},
    color_upload_scratch: []u8 = &.{},
    width: u32 = 0,
    height: u32 = 0,

    pub fn init(allocator: std.mem.Allocator) !Backend {
        var self = Backend{
            .allocator = allocator,
        };
        errdefer self.deinit();
        self.upload_scratch = try allocator.alloc(u8, atlas_size * atlas_size);

        self.program = try linkProgram();
        self.viewport_uniform = gl.glGetUniformLocation(self.program, "u_viewport");
        self.atlas_uniform = gl.glGetUniformLocation(self.program, "u_atlas");
        self.color_atlas_uniform = gl.glGetUniformLocation(self.program, "u_color_atlas");
        self.image_uniform = gl.glGetUniformLocation(self.program, "u_image");

        gl.glGenVertexArrays(1, &self.vao);
        gl.glGenBuffers(1, &self.quad_vbo);
        gl.glGenBuffers(1, &self.instance_vbo);
        gl.glGenTextures(1, &self.atlas_texture);
        gl.glGenTextures(1, &self.color_atlas_texture);
        gl.glGenTextures(1, &self.image_texture);
        if (self.vao == 0 or self.quad_vbo == 0 or self.instance_vbo == 0 or self.atlas_texture == 0 or self.color_atlas_texture == 0 or self.image_texture == 0) {
            return error.OpenGLResourceCreationFailed;
        }

        gl.glBindVertexArray(self.vao);
        gl.glBindBuffer(gl.GL_ARRAY_BUFFER, self.quad_vbo);
        const corners = [_]f32{ 0, 0, 1, 0, 1, 1, 0, 0, 1, 1, 0, 1 };
        gl.glBufferData(gl.GL_ARRAY_BUFFER, @sizeOf(@TypeOf(corners)), &corners, gl.GL_STATIC_DRAW);
        gl.glEnableVertexAttribArray(0);
        gl.glVertexAttribPointer(0, 2, gl.GL_FLOAT, gl.GL_FALSE, 2 * @sizeOf(f32), null);

        gl.glBindBuffer(gl.GL_ARRAY_BUFFER, self.instance_vbo);
        setInstanceAttribute(1, 4, @offsetOf(Instance, "bounds"));
        setInstanceAttribute(2, 4, @offsetOf(Instance, "uv"));
        setInstanceAttribute(3, 2, @offsetOf(Instance, "shape_origin"));
        setInstanceAttribute(4, 2, @offsetOf(Instance, "size"));
        setInstanceAttribute(5, 4, @offsetOf(Instance, "color"));
        setInstanceAttribute(6, 4, @offsetOf(Instance, "clip"));
        setInstanceAttribute(7, 4, @offsetOf(Instance, "params"));
        setInstanceAttribute(8, 4, @offsetOf(Instance, "border_color"));
        setInstanceAttribute(9, 4, @offsetOf(Instance, "shadow_color"));
        setInstanceAttribute(10, 2, @offsetOf(Instance, "triangle_a"));
        setInstanceAttribute(11, 2, @offsetOf(Instance, "triangle_b"));
        setInstanceAttribute(12, 2, @offsetOf(Instance, "triangle_c"));
        setInstanceAttribute(13, 1, @offsetOf(Instance, "mode"));

        configureTexture(self.atlas_texture);
        gl.glTexImage2D(gl.GL_TEXTURE_2D, 0, gl.GL_R8, atlas_size, atlas_size, 0, gl.GL_RED, gl.GL_UNSIGNED_BYTE, null);
        configureTexture(self.color_atlas_texture);
        gl.glTexImage2D(gl.GL_TEXTURE_2D, 0, gl.GL_RGBA8, color_atlas_size, color_atlas_size, 0, gl.GL_RGBA, gl.GL_UNSIGNED_BYTE, null);
        configureTexture(self.image_texture);
        const transparent_pixel = [_]u8{ 0, 0, 0, 0 };
        gl.glTexImage2D(gl.GL_TEXTURE_2D, 0, gl.GL_RGBA8, 1, 1, 0, gl.GL_RGBA, gl.GL_UNSIGNED_BYTE, &transparent_pixel);

        gl.glEnable(gl.GL_BLEND);
        gl.glBlendFunc(gl.GL_SRC_ALPHA, gl.GL_ONE_MINUS_SRC_ALPHA);
        gl.glDisable(gl.GL_DEPTH_TEST);
        gl.glBindVertexArray(0);
        return self;
    }

    pub fn deinit(self: *Backend) void {
        if (self.image_texture != 0) gl.glDeleteTextures(1, &self.image_texture);
        if (self.color_atlas_texture != 0) gl.glDeleteTextures(1, &self.color_atlas_texture);
        if (self.atlas_texture != 0) gl.glDeleteTextures(1, &self.atlas_texture);
        if (self.instance_vbo != 0) gl.glDeleteBuffers(1, &self.instance_vbo);
        if (self.quad_vbo != 0) gl.glDeleteBuffers(1, &self.quad_vbo);
        if (self.vao != 0) gl.glDeleteVertexArrays(1, &self.vao);
        if (self.program != 0) gl.glDeleteProgram(self.program);
        if (self.upload_scratch.len != 0) self.allocator.free(self.upload_scratch);
        if (self.color_upload_scratch.len != 0) self.allocator.free(self.color_upload_scratch);
        self.* = undefined;
    }

    pub fn begin(self: *Backend, width: u32, height: u32, clear: [4]f32) void {
        self.width = width;
        self.height = height;
        gl.glViewport(0, 0, @intCast(width), @intCast(height));
        gl.glDisable(gl.GL_SCISSOR_TEST);
        gl.glDisable(gl.GL_CULL_FACE);
        gl.glDisable(gl.GL_DEPTH_TEST);
        gl.glClearColor(clear[0], clear[1], clear[2], clear[3]);
        gl.glClear(gl.GL_COLOR_BUFFER_BIT);
    }

    pub fn uploadGlyph(self: *Backend, x: u32, y: u32, width: u32, height: u32, pixels: []const u8) void {
        if (width == 0 or height == 0 or x > atlas_size or y > atlas_size or
            width > atlas_size - x or height > atlas_size - y or
            pixels.len != @as(usize, width) * height or pixels.len > self.upload_scratch.len) return;

        const row_bytes: usize = width;
        for (0..height) |row| {
            const dest = row * row_bytes;
            const source = (@as(usize, height) - 1 - row) * row_bytes;
            @memcpy(self.upload_scratch[dest .. dest + row_bytes], pixels[source .. source + row_bytes]);
        }

        gl.glBindTexture(gl.GL_TEXTURE_2D, self.atlas_texture);
        gl.glPixelStorei(gl.GL_UNPACK_ALIGNMENT, 1);
        gl.glPixelStorei(gl.GL_UNPACK_ROW_LENGTH, 0);
        gl.glPixelStorei(gl.GL_UNPACK_SKIP_ROWS, 0);
        gl.glPixelStorei(gl.GL_UNPACK_SKIP_PIXELS, 0);
        gl.glTexSubImage2D(gl.GL_TEXTURE_2D, 0, @intCast(x), @intCast(atlas_size - y - height), @intCast(width), @intCast(height), gl.GL_RED, gl.GL_UNSIGNED_BYTE, self.upload_scratch.ptr);
        gl.glPixelStorei(gl.GL_UNPACK_ALIGNMENT, 4);
    }

    pub fn uploadColorGlyph(self: *Backend, x: u32, y: u32, width: u32, height: u32, pixels: []const u8) void {
        if (width == 0 or height == 0 or x > color_atlas_size or y > color_atlas_size or
            width > color_atlas_size - x or height > color_atlas_size - y) return;
        const byte_count = @as(usize, width) * height * 4;
        if (pixels.len != byte_count or !self.ensureColorUploadCapacity(byte_count)) return;

        const row_bytes: usize = @as(usize, width) * 4;
        for (0..height) |row| {
            const dest = row * row_bytes;
            const source = (@as(usize, height) - 1 - row) * row_bytes;
            @memcpy(self.color_upload_scratch[dest .. dest + row_bytes], pixels[source .. source + row_bytes]);
        }

        gl.glBindTexture(gl.GL_TEXTURE_2D, self.color_atlas_texture);
        gl.glPixelStorei(gl.GL_UNPACK_ALIGNMENT, 4);
        gl.glPixelStorei(gl.GL_UNPACK_ROW_LENGTH, 0);
        gl.glPixelStorei(gl.GL_UNPACK_SKIP_ROWS, 0);
        gl.glPixelStorei(gl.GL_UNPACK_SKIP_PIXELS, 0);
        gl.glTexSubImage2D(gl.GL_TEXTURE_2D, 0, @intCast(x), @intCast(color_atlas_size - y - height), @intCast(width), @intCast(height), gl.GL_RGBA, gl.GL_UNSIGNED_BYTE, self.color_upload_scratch.ptr);
    }

    fn ensureColorUploadCapacity(self: *Backend, required: usize) bool {
        if (required <= self.color_upload_scratch.len) return true;
        const max_capacity = @as(usize, color_atlas_size) * color_atlas_size * 4;
        if (required > max_capacity) return false;
        const doubled = if (self.color_upload_scratch.len == 0) 256 else self.color_upload_scratch.len * 2;
        const capacity = @max(required, @min(doubled, max_capacity));
        self.color_upload_scratch = if (self.color_upload_scratch.len == 0)
            self.allocator.alloc(u8, capacity) catch return false
        else
            self.allocator.realloc(self.color_upload_scratch, capacity) catch return false;
        return true;
    }

    pub fn uploadRGBA(self: *Backend, width: u32, height: u32, pixels: []const u8) !void {
        if (width == 0 or height == 0) return error.InvalidTextureData;
        const pixel_count = std.math.mul(usize, width, height) catch return error.InvalidTextureData;
        const byte_count = std.math.mul(usize, pixel_count, 4) catch return error.InvalidTextureData;
        if (pixels.len != byte_count) return error.InvalidTextureData;
        const flipped = try self.allocator.alloc(u8, pixels.len);
        defer self.allocator.free(flipped);
        const row_bytes: usize = @as(usize, width) * 4;
        for (0..height) |row| {
            const dest = row * row_bytes;
            const source = (@as(usize, height) - 1 - row) * row_bytes;
            @memcpy(flipped[dest .. dest + row_bytes], pixels[source .. source + row_bytes]);
        }

        gl.glBindTexture(gl.GL_TEXTURE_2D, self.image_texture);
        gl.glPixelStorei(gl.GL_UNPACK_ALIGNMENT, 4);
        gl.glPixelStorei(gl.GL_UNPACK_ROW_LENGTH, 0);
        gl.glPixelStorei(gl.GL_UNPACK_SKIP_ROWS, 0);
        gl.glPixelStorei(gl.GL_UNPACK_SKIP_PIXELS, 0);
        gl.glTexImage2D(gl.GL_TEXTURE_2D, 0, gl.GL_RGBA8, @intCast(width), @intCast(height), 0, gl.GL_RGBA, gl.GL_UNSIGNED_BYTE, flipped.ptr);
    }

    pub fn flush(self: *Backend, instances: []const Instance) void {
        if (instances.len == 0 or self.width == 0 or self.height == 0) return;
        gl.glUseProgram(self.program);
        gl.glUniform2f(self.viewport_uniform, @floatFromInt(self.width), @floatFromInt(self.height));
        gl.glUniform1i(self.atlas_uniform, 0);
        gl.glUniform1i(self.image_uniform, 1);
        gl.glUniform1i(self.color_atlas_uniform, 2);
        gl.glActiveTexture(gl.GL_TEXTURE0);
        gl.glBindTexture(gl.GL_TEXTURE_2D, self.atlas_texture);
        gl.glActiveTexture(gl.GL_TEXTURE1);
        gl.glBindTexture(gl.GL_TEXTURE_2D, self.image_texture);
        gl.glActiveTexture(gl.GL_TEXTURE2);
        gl.glBindTexture(gl.GL_TEXTURE_2D, self.color_atlas_texture);
        gl.glBindVertexArray(self.vao);
        gl.glBindBuffer(gl.GL_ARRAY_BUFFER, self.instance_vbo);
        const byte_len: gl.GLsizeiptr = @intCast(instances.len * @sizeOf(Instance));
        gl.glBufferData(gl.GL_ARRAY_BUFFER, byte_len, instances.ptr, gl.GL_STREAM_DRAW);
        gl.glDrawArraysInstanced(gl.GL_TRIANGLES, 0, 6, @intCast(instances.len));
        gl.glBindVertexArray(0);
    }

    fn linkProgram() !gl.GLuint {
        const vertex = try compileShader(gl.GL_VERTEX_SHADER, vertex_shader_source);
        defer gl.glDeleteShader(vertex);
        const fragment = try compileShader(gl.GL_FRAGMENT_SHADER, fragment_shader_source);
        defer gl.glDeleteShader(fragment);

        const program = gl.glCreateProgram();
        if (program == 0) return error.OpenGLProgramCreationFailed;
        errdefer gl.glDeleteProgram(program);
        gl.glAttachShader(program, vertex);
        gl.glAttachShader(program, fragment);
        gl.glLinkProgram(program);
        var status: gl.GLint = 0;
        gl.glGetProgramiv(program, gl.GL_LINK_STATUS, &status);
        if (status == 0) return error.ShaderLinkFailed;
        return program;
    }

    fn compileShader(kind: gl.GLenum, source: []const u8) !gl.GLuint {
        const shader = gl.glCreateShader(kind);
        if (shader == 0) return error.OpenGLShaderCreationFailed;
        errdefer gl.glDeleteShader(shader);
        const source_ptr: [*c]const gl.GLchar = @ptrCast(source.ptr);
        const source_len: gl.GLint = @intCast(source.len);
        gl.glShaderSource(shader, 1, &source_ptr, &source_len);
        gl.glCompileShader(shader);
        var status: gl.GLint = 0;
        gl.glGetShaderiv(shader, gl.GL_COMPILE_STATUS, &status);
        if (status == 0) return error.ShaderCompilationFailed;
        return shader;
    }

    fn configureTexture(texture: gl.GLuint) void {
        gl.glBindTexture(gl.GL_TEXTURE_2D, texture);
        gl.glTexParameteri(gl.GL_TEXTURE_2D, gl.GL_TEXTURE_MIN_FILTER, gl.GL_LINEAR);
        gl.glTexParameteri(gl.GL_TEXTURE_2D, gl.GL_TEXTURE_MAG_FILTER, gl.GL_LINEAR);
        gl.glTexParameteri(gl.GL_TEXTURE_2D, gl.GL_TEXTURE_WRAP_S, gl.GL_CLAMP_TO_EDGE);
        gl.glTexParameteri(gl.GL_TEXTURE_2D, gl.GL_TEXTURE_WRAP_T, gl.GL_CLAMP_TO_EDGE);
    }

    fn setInstanceAttribute(index: gl.GLuint, components: gl.GLint, offset: usize) void {
        gl.glEnableVertexAttribArray(index);
        gl.glVertexAttribPointer(index, components, gl.GL_FLOAT, gl.GL_FALSE, @intCast(@sizeOf(Instance)), @ptrFromInt(offset));
        gl.glVertexAttribDivisor(index, 1);
    }
};

test "color upload scratch grows with its largest uploaded region" {
    var backend = Backend{ .allocator = std.testing.allocator };
    defer if (backend.color_upload_scratch.len > 0) std.testing.allocator.free(backend.color_upload_scratch);

    try std.testing.expectEqual(@as(usize, 0), backend.color_upload_scratch.len);
    try std.testing.expect(backend.ensureColorUploadCapacity(16));
    const initial_capacity = backend.color_upload_scratch.len;
    try std.testing.expect(initial_capacity >= 16);
    try std.testing.expect(initial_capacity < @as(usize, color_atlas_size) * color_atlas_size * 4);

    try std.testing.expect(backend.ensureColorUploadCapacity(8));
    try std.testing.expectEqual(initial_capacity, backend.color_upload_scratch.len);
    try std.testing.expect(backend.ensureColorUploadCapacity(initial_capacity + 1));
    try std.testing.expect(backend.color_upload_scratch.len > initial_capacity);
    try std.testing.expect(!backend.ensureColorUploadCapacity(@as(usize, color_atlas_size) * color_atlas_size * 4 + 1));
}
