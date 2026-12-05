cbuffer Frame : register(b0) {
    float2 viewport_size;
    float2 frame_padding;
};

Texture2D<float> glyph_atlas : register(t0);
Texture2D<float4> image_texture : register(t1);
Texture2D<float4> color_atlas : register(t2);
SamplerState texture_sampler : register(s0);

struct InstanceInput {
    float4 bounds : BOUNDS;
    float4 uv_rect : UVRECT;
    float2 shape_origin : SHAPEORIGIN;
    float2 shape_size : SHAPESIZE;
    float4 color : COLOR;
    float4 clip_rect : CLIPRECT;
    float4 params : PARAMS;
    float4 border_color : BORDERCOLOR;
    float4 shadow_color : SHADOWCOLOR;
    float2 triangle_a : TRIA;
    float2 triangle_b : TRIB;
    float2 triangle_c : TRIC;
    float mode : MODE;
    uint vertex_id : SV_VertexID;
};

struct VertexOutput {
    float4 position : SV_POSITION;
    float2 uv : TEXCOORD0;
    float2 local : TEXCOORD1;
    float2 pixel_position : TEXCOORD2;
    nointerpolation float4 color : COLOR0;
    nointerpolation float4 clip_rect : TEXCOORD3;
    nointerpolation float2 shape_size : TEXCOORD4;
    nointerpolation float4 params : TEXCOORD5;
    nointerpolation float4 border_color : TEXCOORD6;
    nointerpolation float4 shadow_color : TEXCOORD7;
    nointerpolation uint mode : TEXCOORD8;
};

VertexOutput vs_main(InstanceInput input) {
    VertexOutput output;
    float2 corner;
    float2 pixel;
    uint vertex_id = input.vertex_id % 6;

    if (vertex_id == 0) corner = float2(0.0, 0.0);
    else if (vertex_id == 1) corner = float2(1.0, 0.0);
    else if (vertex_id == 2 || vertex_id == 3) corner = float2(0.0, 1.0);
    else if (vertex_id == 4) corner = float2(1.0, 0.0);
    else corner = float2(1.0, 1.0);

    pixel = input.bounds.xy + corner * input.bounds.zw;
    if (input.mode > 2.5 && input.mode < 3.5) {
        if (vertex_id == 0 || vertex_id == 3) pixel = input.triangle_a;
        else if (vertex_id == 1) pixel = input.triangle_b;
        else pixel = input.triangle_c;
    }

    output.position = float4(2.0 * pixel.x / viewport_size.x - 1.0,
        1.0 - 2.0 * pixel.y / viewport_size.y, 0.0, 1.0);
    output.uv = input.uv_rect.xy + corner * input.uv_rect.zw;
    output.local = pixel - input.shape_origin;
    output.pixel_position = pixel;
    output.color = input.color;
    output.clip_rect = input.clip_rect;
    output.shape_size = input.shape_size;
    output.params = input.params;
    output.border_color = input.border_color;
    output.shadow_color = input.shadow_color;
    output.mode = (uint)(input.mode + 0.5);
    return output;
}

float rounded_box_sdf(float2 p, float2 size, float radius) {
    float2 q = abs(p - size * 0.5) - (size * 0.5 - radius);
    return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - radius;
}

float smooth_coverage(float value, float edge) {
    float t = saturate((value - (-edge)) / (2.0 * edge));
    return t * t * (3.0 - 2.0 * t);
}

float4 ps_main(VertexOutput input) : SV_TARGET {
    float4 result;
    if (input.pixel_position.x < input.clip_rect.x || input.pixel_position.y < input.clip_rect.y ||
        input.pixel_position.x > input.clip_rect.x + input.clip_rect.z ||
        input.pixel_position.y > input.clip_rect.y + input.clip_rect.w) discard;

    if (input.mode == 1) {
        float value = glyph_atlas.Sample(texture_sampler, input.uv);
        float edge = max(fwidth(value), 0.0001);
        float coverage = smoothstep(0.5 - edge, 0.5 + edge, value);
        result = float4(input.color.rgb, input.color.a * coverage);
    } else if (input.mode == 2) {
        result = image_texture.Sample(texture_sampler, input.uv) * input.color;
    } else if (input.mode == 5) {
        result = color_atlas.Sample(texture_sampler, input.uv) * input.color;
    } else if (input.mode == 4) {
        float radius = clamp(input.params.x, 0.0, min(input.shape_size.x, input.shape_size.y) * 0.5);
        float distance = rounded_box_sdf(input.local, input.shape_size, radius);
        float edge = max(fwidth(distance), 0.0001);
        float softness = max(input.params.z, edge);
        float outside = max(distance, 0.0);
        float coverage = distance <= 0.0 ? 1.0 : exp(-2.0 * outside * outside / (softness * softness));
        result = float4(input.shadow_color.rgb, input.shadow_color.a * coverage);
    } else if (input.mode == 0) {
        float radius = clamp(input.params.x, 0.0, min(input.shape_size.x, input.shape_size.y) * 0.5);
        float distance = rounded_box_sdf(input.local, input.shape_size, radius);
        float edge = max(fwidth(distance), 0.0001);
        float coverage = 1.0 - smoothstep(-edge, edge, distance);
        float border = input.params.y > 0.0
            ? smoothstep(-input.params.y - edge, -input.params.y + edge, distance)
            : 0.0;
        float4 fill = lerp(input.color, input.border_color, border);
        result = float4(fill.rgb, fill.a * coverage);
    } else {
        result = input.color;
    }
    return result;
}
