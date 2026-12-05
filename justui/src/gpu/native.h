#ifndef JUSTUI_NATIVE_H
#define JUSTUI_NATIVE_H

#include <stdint.h>

#define JU_ATLAS_SIZE 1024

typedef struct JuWindow JuWindow;

enum {
    JU_REDRAW = 1,
    JU_RESIZE = 2,
    JU_CLOSE = 3,
};

typedef struct JuEvent {
    int32_t kind;
    uint32_t width, height;
} JuEvent;

/* Coordinates, clipping, and texture rows are top-left origin on every backend. */
typedef struct JuInstance {
    float bounds[4], uv[4], shape_origin[2], size[2];
    float color[4], clip[4], params[4], border_color[4], shadow_color[4];
    float triangle_a[2], triangle_b[2], triangle_c[2], mode;
} JuInstance;

JuWindow *ju_window_open(const char *title, uint32_t width, uint32_t height);
void ju_window_close(JuWindow *window);
int ju_window_next_event(JuWindow *window, JuEvent *event);
void ju_window_present(JuWindow *window);

int ju_gpu_init(JuWindow *window, const char *shader);
void ju_gpu_deinit(JuWindow *window);
void ju_gpu_begin(JuWindow *window, uint32_t width, uint32_t height, float r, float g, float b, float a);
void ju_gpu_glyph(JuWindow *window, int colored, uint32_t x, uint32_t y, uint32_t w, uint32_t h, const uint8_t *data);
int ju_gpu_image(JuWindow *window, uint32_t w, uint32_t h, const uint8_t *data);
void ju_gpu_draw(JuWindow *window, const JuInstance *instances, uint32_t count);

#endif
