#define COBJMACROS
#define WIN32_LEAN_AND_MEAN
#include "native.h"

#include <windows.h>
#include <d3d11.h>
#include <d3dcompiler.h>
#include <dxgi.h>

#include <limits.h>
#include <stddef.h>
#include <stdlib.h>
#include <string.h>

_Static_assert(sizeof(JuInstance) == 39 * sizeof(float), "JuInstance must match the Zig GPU layout");

enum { EVENT_CAPACITY = 64 };

struct JuWindow {
    HWND hwnd;
    HINSTANCE instance;
    uint32_t width, height;
    JuEvent events[EVENT_CAPACITY];
    unsigned event_head, event_count;
    int closing;

    ID3D11Device *device;
    ID3D11DeviceContext *context;
    IDXGISwapChain *swap_chain;
    ID3D11RenderTargetView *render_target;
    ID3D11VertexShader *vertex_shader;
    ID3D11PixelShader *pixel_shader;
    ID3D11InputLayout *input_layout;
    ID3D11Buffer *instance_buffer;
    ID3D11Buffer *frame_buffer;
    ID3D11Texture2D *glyph_texture;
    ID3D11ShaderResourceView *glyph_view;
    ID3D11Texture2D *color_texture;
    ID3D11ShaderResourceView *color_view;
    ID3D11Texture2D *image_texture;
    ID3D11ShaderResourceView *image_view;
    ID3D11SamplerState *sampler;
    ID3D11BlendState *blend_state;
    ID3D11RasterizerState *rasterizer_state;
    uint32_t instance_capacity;
    uint32_t target_width, target_height;
};

static const char window_class_name[] = "JustUI.D3D11.Window";

static void release_render_target(JuWindow *window) {
    if (window->context) ID3D11DeviceContext_OMSetRenderTargets(window->context, 0, NULL, NULL);
    if (window->render_target) {
        ID3D11RenderTargetView_Release(window->render_target);
        window->render_target = NULL;
    }
}

static void enqueue_event(JuWindow *window, int32_t kind, uint32_t width, uint32_t height) {
    unsigned i;
    if (kind == JU_REDRAW || kind == JU_RESIZE) {
        for (i = 0; i < window->event_count; ++i) {
            unsigned index = (window->event_head + i) % EVENT_CAPACITY;
            if (window->events[index].kind == kind) {
                window->events[index].width = width;
                window->events[index].height = height;
                return;
            }
        }
    }
    if (window->event_count == EVENT_CAPACITY) {
        window->event_head = (window->event_head + 1) % EVENT_CAPACITY;
        --window->event_count;
    }
    i = (window->event_head + window->event_count) % EVENT_CAPACITY;
    window->events[i].kind = kind;
    window->events[i].width = width;
    window->events[i].height = height;
    ++window->event_count;
}

static int dequeue_event(JuWindow *window, JuEvent *event) {
    if (!window->event_count) return 0;
    *event = window->events[window->event_head];
    window->event_head = (window->event_head + 1) % EVENT_CAPACITY;
    --window->event_count;
    return 1;
}

static LRESULT CALLBACK window_proc(HWND hwnd, UINT message, WPARAM wparam, LPARAM lparam) {
    JuWindow *window = (JuWindow *)GetWindowLongPtrA(hwnd, GWLP_USERDATA);
    if (message == WM_NCCREATE) {
        CREATESTRUCTA *create = (CREATESTRUCTA *)lparam;
        window = (JuWindow *)create->lpCreateParams;
        SetWindowLongPtrA(hwnd, GWLP_USERDATA, (LONG_PTR)window);
        window->hwnd = hwnd;
    }
    if (!window) return DefWindowProcA(hwnd, message, wparam, lparam);

    switch (message) {
        case WM_SIZE:
            window->width = (uint32_t)LOWORD(lparam);
            window->height = (uint32_t)HIWORD(lparam);
            enqueue_event(window, JU_RESIZE, window->width, window->height);
            return 0;
        case WM_PAINT: {
            PAINTSTRUCT paint;
            BeginPaint(hwnd, &paint);
            EndPaint(hwnd, &paint);
            if (!window->closing) enqueue_event(window, JU_REDRAW, window->width, window->height);
            return 0;
        }
        case WM_ERASEBKGND:
            return 1;
        case WM_KEYDOWN:
            if (wparam == VK_ESCAPE) PostMessageA(hwnd, WM_CLOSE, 0, 0);
            return 0;
        case WM_CLOSE:
            if (!window->closing) {
                window->closing = 1;
                enqueue_event(window, JU_CLOSE, window->width, window->height);
                ShowWindow(hwnd, SW_HIDE);
            }
            return 0;
        case WM_DESTROY:
            PostQuitMessage(0);
            return 0;
        case WM_DPICHANGED: {
            RECT *suggested = (RECT *)lparam;
            SetWindowPos(hwnd, NULL, suggested->left, suggested->top,
                suggested->right - suggested->left, suggested->bottom - suggested->top,
                SWP_NOACTIVATE | SWP_NOZORDER);
            return 0;
        }
        case WM_NCDESTROY:
            SetWindowLongPtrA(hwnd, GWLP_USERDATA, 0);
            break;
    }
    return DefWindowProcA(hwnd, message, wparam, lparam);
}

static int register_window_class(HINSTANCE instance) {
    WNDCLASSEXA klass;
    ATOM atom;
    memset(&klass, 0, sizeof(klass));
    klass.cbSize = sizeof(klass);
    klass.style = CS_HREDRAW | CS_VREDRAW;
    klass.lpfnWndProc = window_proc;
    klass.hInstance = instance;
    klass.hCursor = LoadCursorA(NULL, IDC_ARROW);
    klass.hbrBackground = (HBRUSH)(COLOR_WINDOW + 1);
    klass.lpszClassName = window_class_name;
    atom = RegisterClassExA(&klass);
    return atom != 0 || GetLastError() == ERROR_CLASS_ALREADY_EXISTS;
}

JuWindow *ju_window_open(const char *title, uint32_t width, uint32_t height) {
    JuWindow *window;
    RECT rect = { 0, 0, (LONG)(width ? width : 1), (LONG)(height ? height : 1) };
    DWORD style = WS_OVERLAPPEDWINDOW;
    HWND hwnd;
    HINSTANCE instance = GetModuleHandleA(NULL);
    if (!register_window_class(instance) || !AdjustWindowRectEx(&rect, style, FALSE, 0)) return NULL;
    window = (JuWindow *)calloc(1, sizeof(*window));
    if (!window) return NULL;
    window->instance = instance;
    hwnd = CreateWindowExA(0, window_class_name, title ? title : "JustUI", style,
        CW_USEDEFAULT, CW_USEDEFAULT, rect.right - rect.left, rect.bottom - rect.top,
        NULL, NULL, instance, window);
    if (!hwnd) {
        free(window);
        return NULL;
    }
    {
        RECT client;
        if (GetClientRect(hwnd, &client)) {
            window->width = (uint32_t)(client.right - client.left);
            window->height = (uint32_t)(client.bottom - client.top);
        }
    }
    ShowWindow(hwnd, SW_SHOW);
    UpdateWindow(hwnd);
    return window;
}

int ju_window_next_event(JuWindow *window, JuEvent *event) {
    MSG message;
    if (!window || !event) return 0;
    for (;;) {
        if (dequeue_event(window, event)) return 1;
        while (PeekMessageA(&message, NULL, 0, 0, PM_REMOVE)) {
            if (message.message == WM_QUIT) {
                if (!window->closing) {
                    window->closing = 1;
                    enqueue_event(window, JU_CLOSE, window->width, window->height);
                }
            } else {
                TranslateMessage(&message);
                DispatchMessageA(&message);
            }
            if (dequeue_event(window, event)) return 1;
        }
        if (!WaitMessage()) return 0;
    }
}

static void release_texture(ID3D11Texture2D **texture, ID3D11ShaderResourceView **view) {
    if (*view) {
        ID3D11ShaderResourceView_Release(*view);
        *view = NULL;
    }
    if (*texture) {
        ID3D11Texture2D_Release(*texture);
        *texture = NULL;
    }
}

void ju_gpu_deinit(JuWindow *window) {
    if (!window) return;
    release_render_target(window);
    release_texture(&window->glyph_texture, &window->glyph_view);
    release_texture(&window->color_texture, &window->color_view);
    release_texture(&window->image_texture, &window->image_view);
    if (window->blend_state) ID3D11BlendState_Release(window->blend_state);
    if (window->rasterizer_state) ID3D11RasterizerState_Release(window->rasterizer_state);
    if (window->sampler) ID3D11SamplerState_Release(window->sampler);
    if (window->frame_buffer) ID3D11Buffer_Release(window->frame_buffer);
    if (window->instance_buffer) ID3D11Buffer_Release(window->instance_buffer);
    if (window->input_layout) ID3D11InputLayout_Release(window->input_layout);
    if (window->pixel_shader) ID3D11PixelShader_Release(window->pixel_shader);
    if (window->vertex_shader) ID3D11VertexShader_Release(window->vertex_shader);
    if (window->swap_chain) IDXGISwapChain_Release(window->swap_chain);
    if (window->context) ID3D11DeviceContext_Release(window->context);
    if (window->device) ID3D11Device_Release(window->device);
    window->blend_state = NULL;
    window->rasterizer_state = NULL;
    window->sampler = NULL;
    window->frame_buffer = NULL;
    window->instance_buffer = NULL;
    window->input_layout = NULL;
    window->pixel_shader = NULL;
    window->vertex_shader = NULL;
    window->swap_chain = NULL;
    window->context = NULL;
    window->device = NULL;
    window->instance_capacity = 0;
    window->target_width = window->target_height = 0;
}

void ju_window_close(JuWindow *window) {
    if (!window) return;
    ju_gpu_deinit(window);
    if (window->hwnd && IsWindow(window->hwnd)) DestroyWindow(window->hwnd);
    free(window);
}

void ju_window_present(JuWindow *window) {
    if (window && window->swap_chain) IDXGISwapChain_Present(window->swap_chain, 1, 0);
}

static int create_texture(JuWindow *window, uint32_t width, uint32_t height, DXGI_FORMAT format,
    const void *pixels, UINT row_pitch, ID3D11Texture2D **texture, ID3D11ShaderResourceView **view) {
    D3D11_TEXTURE2D_DESC desc;
    D3D11_SUBRESOURCE_DATA initial;
    HRESULT result;
    memset(&desc, 0, sizeof(desc));
    desc.Width = width;
    desc.Height = height;
    desc.MipLevels = 1;
    desc.ArraySize = 1;
    desc.Format = format;
    desc.SampleDesc.Count = 1;
    desc.Usage = D3D11_USAGE_DEFAULT;
    desc.BindFlags = D3D11_BIND_SHADER_RESOURCE;
    memset(&initial, 0, sizeof(initial));
    initial.pSysMem = pixels;
    initial.SysMemPitch = row_pitch;
    result = ID3D11Device_CreateTexture2D(window->device, &desc, pixels ? &initial : NULL, texture);
    if (FAILED(result)) return 0;
    result = ID3D11Device_CreateShaderResourceView(window->device, (ID3D11Resource *)*texture, NULL, view);
    if (FAILED(result)) {
        ID3D11Texture2D_Release(*texture);
        *texture = NULL;
        return 0;
    }
    return 1;
}

static int create_render_target(JuWindow *window) {
    static const IID texture2d_iid = {
        0x6f15aaf2, 0xd208, 0x4e89, { 0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c }
    };
    ID3D11Texture2D *back_buffer = NULL;
    HRESULT result = IDXGISwapChain_GetBuffer(window->swap_chain, 0, &texture2d_iid, (void **)&back_buffer);
    if (FAILED(result)) return 0;
    result = ID3D11Device_CreateRenderTargetView(window->device, (ID3D11Resource *)back_buffer, NULL,
        &window->render_target);
    ID3D11Texture2D_Release(back_buffer);
    return SUCCEEDED(result);
}

static int resize_target(JuWindow *window, uint32_t width, uint32_t height) {
    HRESULT result;
    if (!window->swap_chain || !width || !height) return 0;
    if (window->render_target && window->target_width == width && window->target_height == height) return 1;
    release_render_target(window);
    result = IDXGISwapChain_ResizeBuffers(window->swap_chain, 0, width, height, DXGI_FORMAT_UNKNOWN, 0);
    if (FAILED(result)) return 0;
    window->target_width = width;
    window->target_height = height;
    if (!create_render_target(window)) {
        window->target_width = window->target_height = 0;
        return 0;
    }
    return 1;
}

static int create_dynamic_buffer(JuWindow *window, UINT byte_width, UINT bind_flags,
    UINT cpu_access, ID3D11Buffer **buffer) {
    D3D11_BUFFER_DESC desc;
    memset(&desc, 0, sizeof(desc));
    desc.ByteWidth = byte_width;
    desc.Usage = cpu_access ? D3D11_USAGE_DYNAMIC : D3D11_USAGE_DEFAULT;
    desc.BindFlags = bind_flags;
    desc.CPUAccessFlags = cpu_access;
    return SUCCEEDED(ID3D11Device_CreateBuffer(window->device, &desc, NULL, buffer));
}

static int create_atlas(JuWindow *window, int colored) {
    const size_t bytes = (size_t)JU_ATLAS_SIZE * JU_ATLAS_SIZE * (colored ? 4u : 1u);
    void *zeroes = calloc(bytes, 1);
    ID3D11Texture2D **texture = colored ? &window->color_texture : &window->glyph_texture;
    ID3D11ShaderResourceView **view = colored ? &window->color_view : &window->glyph_view;
    int result;
    if (!zeroes) return 0;
    result = create_texture(window, JU_ATLAS_SIZE, JU_ATLAS_SIZE,
        colored ? DXGI_FORMAT_R8G8B8A8_UNORM : DXGI_FORMAT_R8_UNORM,
        zeroes, JU_ATLAS_SIZE * (colored ? 4u : 1u), texture, view);
    free(zeroes);
    return result;
}

int ju_gpu_init(JuWindow *window, const char *shader) {
    static const D3D_FEATURE_LEVEL levels[] = {
        D3D_FEATURE_LEVEL_11_0, D3D_FEATURE_LEVEL_10_1, D3D_FEATURE_LEVEL_10_0
    };
    static const D3D11_INPUT_ELEMENT_DESC elements[] = {
        { "BOUNDS", 0, DXGI_FORMAT_R32G32B32A32_FLOAT, 0, (UINT)offsetof(JuInstance, bounds), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "UVRECT", 0, DXGI_FORMAT_R32G32B32A32_FLOAT, 0, (UINT)offsetof(JuInstance, uv), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "SHAPEORIGIN", 0, DXGI_FORMAT_R32G32_FLOAT, 0, (UINT)offsetof(JuInstance, shape_origin), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "SHAPESIZE", 0, DXGI_FORMAT_R32G32_FLOAT, 0, (UINT)offsetof(JuInstance, size), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "COLOR", 0, DXGI_FORMAT_R32G32B32A32_FLOAT, 0, (UINT)offsetof(JuInstance, color), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "CLIPRECT", 0, DXGI_FORMAT_R32G32B32A32_FLOAT, 0, (UINT)offsetof(JuInstance, clip), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "PARAMS", 0, DXGI_FORMAT_R32G32B32A32_FLOAT, 0, (UINT)offsetof(JuInstance, params), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "BORDERCOLOR", 0, DXGI_FORMAT_R32G32B32A32_FLOAT, 0, (UINT)offsetof(JuInstance, border_color), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "SHADOWCOLOR", 0, DXGI_FORMAT_R32G32B32A32_FLOAT, 0, (UINT)offsetof(JuInstance, shadow_color), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "TRIA", 0, DXGI_FORMAT_R32G32_FLOAT, 0, (UINT)offsetof(JuInstance, triangle_a), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "TRIB", 0, DXGI_FORMAT_R32G32_FLOAT, 0, (UINT)offsetof(JuInstance, triangle_b), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "TRIC", 0, DXGI_FORMAT_R32G32_FLOAT, 0, (UINT)offsetof(JuInstance, triangle_c), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
        { "MODE", 0, DXGI_FORMAT_R32_FLOAT, 0, (UINT)offsetof(JuInstance, mode), D3D11_INPUT_PER_INSTANCE_DATA, 1 },
    };
    DXGI_SWAP_CHAIN_DESC swap_desc;
    D3D11_SAMPLER_DESC sampler_desc;
    D3D11_BLEND_DESC blend_desc;
    D3D11_RASTERIZER_DESC rasterizer_desc;
    D3D11_BUFFER_DESC frame_desc;
    ID3D10Blob *vertex_blob = NULL, *pixel_blob = NULL, *errors = NULL;
    D3D_DRIVER_TYPE driver_type = D3D_DRIVER_TYPE_HARDWARE;
    D3D_FEATURE_LEVEL selected_level;
    UINT creation_flags = D3D11_CREATE_DEVICE_BGRA_SUPPORT;
    char warp_env[8];
    HRESULT result;
    RECT client;
    if (!window || !shader || window->device) return 0;

    if (GetEnvironmentVariableA("JUSTUI_D3D11_WARP", warp_env, sizeof(warp_env)) == 1 && warp_env[0] == '1')
        driver_type = D3D_DRIVER_TYPE_WARP;
    memset(&swap_desc, 0, sizeof(swap_desc));
    swap_desc.BufferDesc.Format = DXGI_FORMAT_R8G8B8A8_UNORM;
    swap_desc.SampleDesc.Count = 1;
    swap_desc.BufferUsage = DXGI_USAGE_RENDER_TARGET_OUTPUT;
    swap_desc.BufferCount = 2;
    swap_desc.OutputWindow = window->hwnd;
    swap_desc.Windowed = TRUE;
    swap_desc.SwapEffect = DXGI_SWAP_EFFECT_DISCARD;
    result = D3D11CreateDeviceAndSwapChain(NULL, driver_type, NULL, creation_flags,
        levels, (UINT)(sizeof(levels) / sizeof(levels[0])), D3D11_SDK_VERSION,
        &swap_desc, &window->swap_chain, &window->device, &selected_level, &window->context);
    if (FAILED(result) && driver_type == D3D_DRIVER_TYPE_HARDWARE) {
        if (window->swap_chain) IDXGISwapChain_Release(window->swap_chain);
        if (window->context) ID3D11DeviceContext_Release(window->context);
        if (window->device) ID3D11Device_Release(window->device);
        window->swap_chain = NULL;
        window->context = NULL;
        window->device = NULL;
        driver_type = D3D_DRIVER_TYPE_WARP;
        result = D3D11CreateDeviceAndSwapChain(NULL, driver_type, NULL, creation_flags,
            levels, (UINT)(sizeof(levels) / sizeof(levels[0])), D3D11_SDK_VERSION,
            &swap_desc, &window->swap_chain, &window->device, &selected_level, &window->context);
    }
    if (FAILED(result)) goto fail;

    result = D3DCompile(shader, strlen(shader), "justui/d3d11.hlsl", NULL, NULL,
        "vs_main", "vs_4_0", D3DCOMPILE_ENABLE_STRICTNESS, 0, &vertex_blob, &errors);
    if (FAILED(result)) goto fail;
    if (errors) { ID3D10Blob_Release(errors); errors = NULL; }
    result = D3DCompile(shader, strlen(shader), "justui/d3d11.hlsl", NULL, NULL,
        "ps_main", "ps_4_0", D3DCOMPILE_ENABLE_STRICTNESS, 0, &pixel_blob, &errors);
    if (FAILED(result)) goto fail;
    if (errors) { ID3D10Blob_Release(errors); errors = NULL; }
    result = ID3D11Device_CreateVertexShader(window->device, ID3D10Blob_GetBufferPointer(vertex_blob),
        ID3D10Blob_GetBufferSize(vertex_blob), NULL, &window->vertex_shader);
    if (FAILED(result)) goto fail;
    result = ID3D11Device_CreatePixelShader(window->device, ID3D10Blob_GetBufferPointer(pixel_blob),
        ID3D10Blob_GetBufferSize(pixel_blob), NULL, &window->pixel_shader);
    if (FAILED(result)) goto fail;
    result = ID3D11Device_CreateInputLayout(window->device, elements,
        (UINT)(sizeof(elements) / sizeof(elements[0])), ID3D10Blob_GetBufferPointer(vertex_blob),
        ID3D10Blob_GetBufferSize(vertex_blob), &window->input_layout);
    if (FAILED(result)) goto fail;
    if (!create_dynamic_buffer(window, sizeof(JuInstance), D3D11_BIND_VERTEX_BUFFER,
        D3D11_CPU_ACCESS_WRITE, &window->instance_buffer)) goto fail;

    memset(&frame_desc, 0, sizeof(frame_desc));
    frame_desc.ByteWidth = 16;
    frame_desc.Usage = D3D11_USAGE_DEFAULT;
    frame_desc.BindFlags = D3D11_BIND_CONSTANT_BUFFER;
    if (FAILED(ID3D11Device_CreateBuffer(window->device, &frame_desc, NULL, &window->frame_buffer))) goto fail;

    memset(&sampler_desc, 0, sizeof(sampler_desc));
    sampler_desc.Filter = D3D11_FILTER_MIN_MAG_MIP_LINEAR;
    sampler_desc.AddressU = sampler_desc.AddressV = sampler_desc.AddressW = D3D11_TEXTURE_ADDRESS_CLAMP;
    sampler_desc.MaxLOD = D3D11_FLOAT32_MAX;
    if (FAILED(ID3D11Device_CreateSamplerState(window->device, &sampler_desc, &window->sampler))) goto fail;

    memset(&blend_desc, 0, sizeof(blend_desc));
    blend_desc.RenderTarget[0].BlendEnable = TRUE;
    blend_desc.RenderTarget[0].SrcBlend = D3D11_BLEND_SRC_ALPHA;
    blend_desc.RenderTarget[0].DestBlend = D3D11_BLEND_INV_SRC_ALPHA;
    blend_desc.RenderTarget[0].BlendOp = D3D11_BLEND_OP_ADD;
    blend_desc.RenderTarget[0].SrcBlendAlpha = D3D11_BLEND_ONE;
    blend_desc.RenderTarget[0].DestBlendAlpha = D3D11_BLEND_INV_SRC_ALPHA;
    blend_desc.RenderTarget[0].BlendOpAlpha = D3D11_BLEND_OP_ADD;
    blend_desc.RenderTarget[0].RenderTargetWriteMask = D3D11_COLOR_WRITE_ENABLE_ALL;
    if (FAILED(ID3D11Device_CreateBlendState(window->device, &blend_desc, &window->blend_state))) goto fail;

    memset(&rasterizer_desc, 0, sizeof(rasterizer_desc));
    rasterizer_desc.FillMode = D3D11_FILL_SOLID;
    rasterizer_desc.CullMode = D3D11_CULL_NONE;
    rasterizer_desc.DepthClipEnable = TRUE;
    if (FAILED(ID3D11Device_CreateRasterizerState(window->device, &rasterizer_desc,
        &window->rasterizer_state))) goto fail;

    if (!create_atlas(window, 0) || !create_atlas(window, 1)) goto fail;
    if (!GetClientRect(window->hwnd, &client)) goto fail;
    window->width = (uint32_t)(client.right - client.left);
    window->height = (uint32_t)(client.bottom - client.top);
    if (window->width && window->height && !resize_target(window, window->width, window->height)) goto fail;
    ID3D10Blob_Release(vertex_blob);
    ID3D10Blob_Release(pixel_blob);
    if (errors) ID3D10Blob_Release(errors);
    return 1;

fail:
    if (vertex_blob) ID3D10Blob_Release(vertex_blob);
    if (pixel_blob) ID3D10Blob_Release(pixel_blob);
    if (errors) ID3D10Blob_Release(errors);
    ju_gpu_deinit(window);
    return 0;
}

void ju_gpu_begin(JuWindow *window, uint32_t width, uint32_t height, float r, float g, float b, float a) {
    struct { float width, height, pad[2]; } frame = { (float)width, (float)height, { 0, 0 } };
    D3D11_VIEWPORT viewport;
    const float clear[4] = { r, g, b, a };
    if (!window || !window->context || !width || !height || !resize_target(window, width, height)) return;
    memset(&viewport, 0, sizeof(viewport));
    viewport.Width = (float)width;
    viewport.Height = (float)height;
    viewport.MinDepth = 0.0f;
    viewport.MaxDepth = 1.0f;
    ID3D11DeviceContext_OMSetRenderTargets(window->context, 1, &window->render_target, NULL);
    ID3D11DeviceContext_RSSetViewports(window->context, 1, &viewport);
    ID3D11DeviceContext_RSSetState(window->context, window->rasterizer_state);
    ID3D11DeviceContext_OMSetBlendState(window->context, window->blend_state, NULL, 0xffffffffu);
    ID3D11DeviceContext_ClearRenderTargetView(window->context, window->render_target, clear);
    ID3D11DeviceContext_UpdateSubresource(window->context, (ID3D11Resource *)window->frame_buffer,
        0, NULL, &frame, 0, 0);
    ID3D11DeviceContext_VSSetConstantBuffers(window->context, 0, 1, &window->frame_buffer);
}

void ju_gpu_glyph(JuWindow *window, int colored, uint32_t x, uint32_t y,
    uint32_t width, uint32_t height, const uint8_t *data) {
    D3D11_BOX box;
    ID3D11Texture2D *texture;
    UINT bytes_per_pixel = colored ? 4u : 1u;
    if (!window || !window->context || !data || !width || !height ||
        x > JU_ATLAS_SIZE || y > JU_ATLAS_SIZE || width > JU_ATLAS_SIZE - x || height > JU_ATLAS_SIZE - y) return;
    texture = colored ? window->color_texture : window->glyph_texture;
    if (!texture) return;
    box.left = x;
    box.top = y;
    box.front = 0;
    box.right = x + width;
    box.bottom = y + height;
    box.back = 1;
    ID3D11DeviceContext_UpdateSubresource(window->context, (ID3D11Resource *)texture,
        0, &box, data, width * bytes_per_pixel, 0);
}

int ju_gpu_image(JuWindow *window, uint32_t width, uint32_t height, const uint8_t *data) {
    ID3D11Texture2D *texture = NULL;
    ID3D11ShaderResourceView *view = NULL;
    size_t row_pitch;
    if (!window || !window->device || !data || !width || !height ||
        (size_t)width > UINT_MAX / 4u || (size_t)width * 4u > SIZE_MAX / height) return 0;
    row_pitch = (size_t)width * 4u;
    if (row_pitch > UINT_MAX || !create_texture(window, width, height, DXGI_FORMAT_R8G8B8A8_UNORM,
        data, (UINT)row_pitch, &texture, &view)) return 0;
    release_texture(&window->image_texture, &window->image_view);
    window->image_texture = texture;
    window->image_view = view;
    return 1;
}

static int ensure_instance_capacity(JuWindow *window, uint32_t count) {
    uint32_t capacity;
    ID3D11Buffer *buffer = NULL;
    if (count <= window->instance_capacity) return 1;
    capacity = window->instance_capacity ? window->instance_capacity : 64;
    while (capacity < count) {
        if (capacity > UINT_MAX / 2) { capacity = count; break; }
        capacity *= 2;
    }
    if (capacity > UINT_MAX / sizeof(JuInstance)) return 0;
    if (!create_dynamic_buffer(window, capacity * (UINT)sizeof(JuInstance),
        D3D11_BIND_VERTEX_BUFFER, D3D11_CPU_ACCESS_WRITE, &buffer)) return 0;
    if (window->instance_buffer) ID3D11Buffer_Release(window->instance_buffer);
    window->instance_buffer = buffer;
    window->instance_capacity = capacity;
    return 1;
}

void ju_gpu_draw(JuWindow *window, const JuInstance *instances, uint32_t count) {
    D3D11_MAPPED_SUBRESOURCE mapped;
    UINT stride = sizeof(JuInstance), offset = 0;
    ID3D11Buffer *buffer;
    ID3D11ShaderResourceView *views[3];
    if (!window || !window->context || !instances || !count || !window->render_target ||
        !ensure_instance_capacity(window, count)) return;
    if (FAILED(ID3D11DeviceContext_Map(window->context, (ID3D11Resource *)window->instance_buffer,
        0, D3D11_MAP_WRITE_DISCARD, 0, &mapped))) return;
    memcpy(mapped.pData, instances, (size_t)count * sizeof(JuInstance));
    ID3D11DeviceContext_Unmap(window->context, (ID3D11Resource *)window->instance_buffer, 0);
    buffer = window->instance_buffer;
    views[0] = window->glyph_view;
    views[1] = window->image_view;
    views[2] = window->color_view;
    ID3D11DeviceContext_IASetInputLayout(window->context, window->input_layout);
    ID3D11DeviceContext_IASetVertexBuffers(window->context, 0, 1, &buffer, &stride, &offset);
    ID3D11DeviceContext_IASetPrimitiveTopology(window->context, D3D11_PRIMITIVE_TOPOLOGY_TRIANGLELIST);
    ID3D11DeviceContext_VSSetShader(window->context, window->vertex_shader, NULL, 0);
    ID3D11DeviceContext_PSSetShader(window->context, window->pixel_shader, NULL, 0);
    ID3D11DeviceContext_PSSetShaderResources(window->context, 0, 3, views);
    ID3D11DeviceContext_PSSetSamplers(window->context, 0, 1, &window->sampler);
    ID3D11DeviceContext_DrawInstanced(window->context, 6, count, 0, 0);
}
