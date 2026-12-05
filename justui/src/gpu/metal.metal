#include <metal_stdlib>
using namespace metal;

struct JuInstance {
    packed_float4 bounds;
    packed_float4 uv;
    packed_float2 shape_origin;
    packed_float2 size;
    packed_float4 color;
    packed_float4 clip;
    packed_float4 params;
    packed_float4 border_color;
    packed_float4 shadow_color;
    packed_float2 triangle_a;
    packed_float2 triangle_b;
    packed_float2 triangle_c;
    float mode;
};

struct JuVertexOut {
    float4 position [[position]];
    float2 uv;
    float2 local_position;
    float2 size;
    float4 color;
    float4 clip;
    float4 params;
    float4 border_color;
    float4 shadow_color;
    uint mode [[flat]];
};

vertex JuVertexOut ju_vertex(
    uint vertex_id [[vertex_id]],
    uint instance_id [[instance_id]],
    const device JuInstance *instances [[buffer(0)]],
    constant float2 &viewport [[buffer(1)]]) {
    const device JuInstance &instance = instances[instance_id];
    float2 corner;
    switch (vertex_id) {
        case 0: corner = float2(0.0f, 0.0f); break;
        case 1: corner = float2(1.0f, 0.0f); break;
        case 2: corner = float2(0.0f, 1.0f); break;
        case 3: corner = float2(0.0f, 1.0f); break;
        case 4: corner = float2(1.0f, 0.0f); break;
        default: corner = float2(1.0f, 1.0f); break;
    }

    float2 position = float2(instance.bounds.x, instance.bounds.y) +
                      corner * float2(instance.bounds.z, instance.bounds.w);
    uint mode = uint(instance.mode + 0.5f);
    if (mode == 3) {
        switch (vertex_id) {
            case 0:
            case 3: position = float2(instance.triangle_a.x, instance.triangle_a.y); break;
            case 1: position = float2(instance.triangle_b.x, instance.triangle_b.y); break;
            case 2:
            case 4: position = float2(instance.triangle_c.x, instance.triangle_c.y); break;
            default: position = float2(instance.triangle_a.x, instance.triangle_a.y); break;
        }
    }

    JuVertexOut out;
    out.position = float4(2.0f * position.x / viewport.x - 1.0f,
                          1.0f - 2.0f * position.y / viewport.y, 0.0f, 1.0f);
    out.uv = float2(instance.uv.x, instance.uv.y) + corner * float2(instance.uv.z, instance.uv.w);
    out.local_position = position - float2(instance.shape_origin.x, instance.shape_origin.y);
    out.size = float2(instance.size.x, instance.size.y);
    out.color = float4(instance.color.x, instance.color.y, instance.color.z, instance.color.w);
    out.clip = float4(instance.clip.x, instance.clip.y, instance.clip.z, instance.clip.w);
    out.params = float4(instance.params.x, instance.params.y, instance.params.z, instance.params.w);
    out.border_color = float4(instance.border_color.x, instance.border_color.y,
                              instance.border_color.z, instance.border_color.w);
    out.shadow_color = float4(instance.shadow_color.x, instance.shadow_color.y,
                              instance.shadow_color.z, instance.shadow_color.w);
    out.mode = mode;
    return out;
}

static float rounded_box_distance(float2 point, float2 size, float radius) {
    radius = clamp(radius, 0.0f, min(size.x, size.y) * 0.5f);
    float2 half_size = size * 0.5f;
    float2 q = abs(point - half_size) - (half_size - radius);
    return length(max(q, float2(0.0f))) + min(max(q.x, q.y), 0.0f) - radius;
}

fragment float4 ju_fragment(
    JuVertexOut in [[stage_in]],
    texture2d<float> atlas [[texture(0)]],
    texture2d<float> color_atlas [[texture(1)]],
    texture2d<float> image [[texture(2)]],
    sampler image_sampler [[sampler(0)]]) {
    float2 pixel = in.position.xy;
    if (pixel.x < in.clip.x || pixel.y < in.clip.y ||
        pixel.x >= in.clip.x + in.clip.z || pixel.y >= in.clip.y + in.clip.w) discard_fragment();

    if (in.mode == 1) {
        float distance = atlas.sample(image_sampler, in.uv).r;
        float coverage = smoothstep(0.42f, 0.58f, distance);
        return float4(in.color.rgb, in.color.a * coverage);
    }
    if (in.mode == 2) return image.sample(image_sampler, in.uv) * in.color;
    if (in.mode == 5) return color_atlas.sample(image_sampler, in.uv) * in.color;
    if (in.mode == 4) {
        float distance = rounded_box_distance(in.local_position, in.size, in.params.x);
        float sigma = max(in.params.z / 3.0f, 0.35f);
        float outside = max(distance, 0.0f);
        float coverage = distance <= 0.0f ? 1.0f : exp(-(outside * outside) / (2.0f * sigma * sigma));
        return float4(in.shadow_color.rgb, in.shadow_color.a * coverage);
    }
    if (in.mode == 0) {
        float distance = rounded_box_distance(in.local_position, in.size, in.params.x);
        float edge = max(fwidth(distance), 0.75f);
        float coverage = 1.0f - smoothstep(-edge, edge, distance);
        float border_width = clamp(in.params.y, 0.0f, min(in.size.x, in.size.y) * 0.5f);
        float4 color = in.color;
        if (border_width > 0.0f) {
            float2 inner_size = max(in.size - 2.0f * border_width, float2(0.0f));
            float inner_distance = rounded_box_distance(in.local_position - border_width, inner_size,
                                                        in.params.x - border_width);
            float inner_coverage = 1.0f - smoothstep(-edge, edge, inner_distance);
            color = mix(in.border_color, in.color, inner_coverage);
        }
        color.a *= coverage;
        return color;
    }
    return in.color;
}
