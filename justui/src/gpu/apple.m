#import <Cocoa/Cocoa.h>
#import <Metal/Metal.h>
#import <QuartzCore/CAMetalLayer.h>

#include "native.h"

#include <limits.h>
#include <math.h>
#include <stdio.h>
#include <string.h>

_Static_assert(sizeof(JuInstance) == 156, "JuInstance must match the Metal shader layout");

@interface JuWindowBox : NSObject <NSWindowDelegate, NSApplicationDelegate>
@property(nonatomic, strong) NSWindow *window;
@property(nonatomic, strong) NSView *view;
@property(nonatomic, strong) CAMetalLayer *layer;
@property(nonatomic, strong) NSCondition *eventCondition;
@property(nonatomic, strong) NSMutableArray<NSData *> *events;
@property(nonatomic) BOOL closed;
@property(nonatomic, strong) id<MTLDevice> device;
@property(nonatomic, strong) id<MTLCommandQueue> commandQueue;
@property(nonatomic, strong) id<MTLRenderPipelineState> pipeline;
@property(nonatomic, strong) id<MTLSamplerState> sampler;
@property(nonatomic, strong) id<MTLTexture> atlas;
@property(nonatomic, strong) id<MTLTexture> colorAtlas;
@property(nonatomic, strong) id<MTLTexture> image;
@property(nonatomic, strong) id<CAMetalDrawable> drawable;
@property(nonatomic, strong) id<MTLCommandBuffer> commandBuffer;
@property(nonatomic, strong) id<MTLRenderCommandEncoder> encoder;
@property(nonatomic) BOOL gpuReady;
@end

@implementation JuWindowBox

- (instancetype)init {
    self = [super init];
    if (self) {
        _eventCondition = [[NSCondition alloc] init];
        _events = [[NSMutableArray alloc] init];
    }
    return self;
}

- (void)enqueue:(JuEvent)event {
    NSData *data = [NSData dataWithBytes:&event length:sizeof(event)];
    [self.eventCondition lock];
    [self.events addObject:data];
    [self.eventCondition signal];
    [self.eventCondition unlock];
}

- (BOOL)takeEvent:(JuEvent *)event {
    [self.eventCondition lock];
    NSData *data = self.events.firstObject;
    if (data) {
        [data getBytes:event length:sizeof(*event)];
        [self.events removeObjectAtIndex:0];
    }
    [self.eventCondition unlock];
    return data != nil;
}

- (CGSize)updateBackingSize {
    if (!self.window || !self.view || !self.layer) return CGSizeZero;
    self.layer.contentsScale = self.window.backingScaleFactor;
    self.layer.frame = self.view.bounds;
    NSRect backing = [self.view convertRectToBacking:self.view.bounds];
    CGSize size = CGSizeMake(ceil(backing.size.width), ceil(backing.size.height));
    self.layer.drawableSize = size;
    return size;
}

- (void)enqueueResize {
    CGSize size = [self updateBackingSize];
    JuEvent event = { .kind = JU_RESIZE, .width = (uint32_t)MAX(size.width, 0), .height = (uint32_t)MAX(size.height, 0) };
    [self enqueue:event];
}

- (void)finishFrame {
    if (self.encoder) [self.encoder endEncoding];
    if (self.commandBuffer) {
        if (self.drawable) [self.commandBuffer presentDrawable:self.drawable];
        [self.commandBuffer commit];
    }
    self.encoder = nil;
    self.commandBuffer = nil;
    self.drawable = nil;
}

- (BOOL)beginRenderPassWithLoadAction:(MTLLoadAction)loadAction clearColor:(MTLClearColor)clearColor {
    if (!self.commandBuffer || !self.drawable) return NO;
    MTLRenderPassDescriptor *pass = [MTLRenderPassDescriptor renderPassDescriptor];
    pass.colorAttachments[0].texture = self.drawable.texture;
    pass.colorAttachments[0].loadAction = loadAction;
    pass.colorAttachments[0].storeAction = MTLStoreActionStore;
    pass.colorAttachments[0].clearColor = clearColor;
    self.encoder = [self.commandBuffer renderCommandEncoderWithDescriptor:pass];
    if (!self.encoder) return NO;
    [self.encoder setRenderPipelineState:self.pipeline];
    [self.encoder setFragmentTexture:self.atlas atIndex:0];
    [self.encoder setFragmentTexture:self.colorAtlas atIndex:1];
    [self.encoder setFragmentTexture:self.image atIndex:2];
    [self.encoder setFragmentSamplerState:self.sampler atIndex:0];
    return YES;
}

- (BOOL)uploadBytes:(const void *)bytes
             length:(NSUInteger)length
        bytesPerRow:(NSUInteger)bytesPerRow
              width:(NSUInteger)width
             height:(NSUInteger)height
                 to:(id<MTLTexture>)texture
                 at:(MTLOrigin)origin {
    if (!bytes || !texture || !self.commandQueue || width == 0 || height == 0 || bytesPerRow == 0 ||
        height > NSUIntegerMax / bytesPerRow || length != bytesPerRow * height ||
        bytesPerRow > NSUIntegerMax - 255u) return NO;
    NSUInteger stagingBytesPerRow = (bytesPerRow + 255u) & ~(NSUInteger)255u;
    if (height > NSUIntegerMax / stagingBytesPerRow) return NO;
    NSUInteger stagingLength = stagingBytesPerRow * height;
    id<MTLBuffer> staging = [self.device newBufferWithLength:stagingLength options:MTLResourceStorageModeShared];
    if (!staging) return NO;
    uint8_t *stagingBytes = staging.contents;
    for (NSUInteger row = 0; row < height; row++) {
        memcpy(stagingBytes + row * stagingBytesPerRow,
               (const uint8_t *)bytes + row * bytesPerRow,
               bytesPerRow);
    }

    BOOL resumeFrame = self.commandBuffer != nil && self.drawable != nil;
    id<MTLCommandBuffer> commandBuffer = resumeFrame ? self.commandBuffer : [self.commandQueue commandBuffer];
    if (!commandBuffer) return NO;
    if (resumeFrame && self.encoder) {
        [self.encoder endEncoding];
        self.encoder = nil;
    }

    id<MTLBlitCommandEncoder> blit = [commandBuffer blitCommandEncoder];
    if (!blit) {
        if (resumeFrame) [self beginRenderPassWithLoadAction:MTLLoadActionLoad clearColor:MTLClearColorMake(0, 0, 0, 0)];
        return NO;
    }
    [blit copyFromBuffer:staging
            sourceOffset:0
       sourceBytesPerRow:stagingBytesPerRow
     sourceBytesPerImage:stagingLength
              sourceSize:MTLSizeMake(width, height, 1)
               toTexture:texture
        destinationSlice:0
        destinationLevel:0
       destinationOrigin:origin];
    [blit endEncoding];

    if (resumeFrame) {
        return [self beginRenderPassWithLoadAction:MTLLoadActionLoad clearColor:MTLClearColorMake(0, 0, 0, 0)];
    }
    [commandBuffer commit];
    return YES;
}

- (void)windowDidResize:(NSNotification *)notification {
    (void)notification;
    [self enqueueResize];
}

- (void)windowDidChangeBackingProperties:(NSNotification *)notification {
    (void)notification;
    [self enqueueResize];
}

- (void)windowDidExpose:(NSNotification *)notification {
    (void)notification;
    [self enqueue:(JuEvent){ .kind = JU_REDRAW }];
}

- (void)windowDidBecomeKey:(NSNotification *)notification {
    (void)notification;
    [self enqueue:(JuEvent){ .kind = JU_REDRAW }];
}

- (BOOL)windowShouldClose:(NSWindow *)sender {
    (void)sender;
    return YES;
}

- (void)windowWillClose:(NSNotification *)notification {
    (void)notification;
    self.closed = YES;
    [self enqueue:(JuEvent){ .kind = JU_CLOSE }];
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
    (void)sender;
    return NO;
}

@end

static JuWindowBox *boxFor(JuWindow *window) {
    return window ? (__bridge JuWindowBox *)window : nil;
}

static id<MTLTexture> makeTexture(id<MTLDevice> device, NSUInteger width, NSUInteger height, MTLPixelFormat format) {
    MTLTextureDescriptor *descriptor = [[MTLTextureDescriptor alloc] init];
    descriptor.textureType = MTLTextureType2D;
    descriptor.pixelFormat = format;
    descriptor.width = width;
    descriptor.height = height;
    descriptor.mipmapLevelCount = 1;
    descriptor.storageMode = MTLStorageModeShared;
    descriptor.usage = MTLTextureUsageShaderRead;
    return [device newTextureWithDescriptor:descriptor];
}

JuWindow *ju_window_open(const char *title, uint32_t width, uint32_t height) {
    if (![NSThread isMainThread] || width == 0 || height == 0) return NULL;

    @autoreleasepool {
        NSApplication *application = [NSApplication sharedApplication];
        [application setActivationPolicy:NSApplicationActivationPolicyRegular];
        [application finishLaunching];

        JuWindowBox *box = [[JuWindowBox alloc] init];
        NSRect frame = NSMakeRect(0, 0, width, height);
        NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
                                  NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable;
        box.window = [[NSWindow alloc] initWithContentRect:frame styleMask:style
                                                  backing:NSBackingStoreBuffered defer:NO];
        if (!box.window) return NULL;
        box.window.releasedWhenClosed = NO;

        box.view = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, width, height)];
        box.view.wantsLayer = YES;
        box.view.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        box.layer = [CAMetalLayer layer];
        box.layer.frame = box.view.bounds;
        box.layer.framebufferOnly = YES;
        box.layer.pixelFormat = MTLPixelFormatBGRA8Unorm;
        box.view.layerContentsRedrawPolicy = NSViewLayerContentsRedrawNever;
        box.view.layer = box.layer;
        [box.window setContentView:box.view];
        box.window.delegate = box;
        box.window.acceptsMouseMovedEvents = YES;
        box.window.title = title ? [NSString stringWithUTF8String:title] : @"justui";
        if (!box.window.title) box.window.title = @"justui";
        [box.window center];
        application.delegate = box;
        [[NSNotificationCenter defaultCenter] addObserver:box selector:@selector(windowDidExpose:)
                                                     name:NSWindowDidExposeNotification object:box.window];
        [box.window makeKeyAndOrderFront:nil];
        [application activateIgnoringOtherApps:YES];

        [box enqueueResize];
        [box enqueue:(JuEvent){ .kind = JU_REDRAW }];
        return (__bridge_retained JuWindow *)box;
    }
}

void ju_window_close(JuWindow *window) {
    if (!window || ![NSThread isMainThread]) return;
    @autoreleasepool {
        JuWindowBox *box = (__bridge_transfer JuWindowBox *)window;
        [box finishFrame];
        [[NSNotificationCenter defaultCenter] removeObserver:box name:NSWindowDidExposeNotification object:box.window];
        box.window.delegate = nil;
        if (NSApp.delegate == box) NSApp.delegate = nil;
        [box.window close];
        box.window = nil;
        box.view = nil;
        box.layer = nil;
    }
}

int ju_window_next_event(JuWindow *window, JuEvent *event) {
    if (!window || !event || ![NSThread isMainThread]) return 0;
    JuWindowBox *box = boxFor(window);
    for (;;) {
        if ([box takeEvent:event]) return 1;
        if (box.closed) return 0;
        @autoreleasepool {
            NSEvent *nativeEvent = [NSApp nextEventMatchingMask:NSEventMaskAny
                                                      untilDate:[NSDate distantFuture]
                                                         inMode:NSDefaultRunLoopMode
                                                        dequeue:YES];
            if (!nativeEvent) continue;
            if (nativeEvent.window == box.window && nativeEvent.type == NSEventTypeKeyDown && nativeEvent.keyCode == 53) {
                [box.window performClose:nil];
            } else {
                [NSApp sendEvent:nativeEvent];
                [NSApp updateWindows];
            }
        }
    }
}

void ju_window_present(JuWindow *window) {
    @autoreleasepool {
        if (!window || ![NSThread isMainThread]) return;
        [boxFor(window) finishFrame];
    }
}

int ju_gpu_init(JuWindow *window, const char *shader) {
    JuWindowBox *box = boxFor(window);
    if (!box || !shader || ![NSThread isMainThread]) return 0;
    @autoreleasepool {
        [box finishFrame];
        box.gpuReady = NO;
        box.device = MTLCreateSystemDefaultDevice();
        if (!box.device) return 0;
        box.commandQueue = [box.device newCommandQueue];
        box.layer.device = box.device;
        NSError *error = nil;
        NSString *source = [NSString stringWithUTF8String:shader];
        id<MTLLibrary> library = source ? [box.device newLibraryWithSource:source options:nil error:&error] : nil;
        if (!library) {
            fprintf(stderr, "justui: Metal shader compilation failed: %s\n",
                    error.localizedDescription.UTF8String ?: "invalid shader source");
            return 0;
        }
        id<MTLFunction> vertex = [library newFunctionWithName:@"ju_vertex"];
        id<MTLFunction> fragment = [library newFunctionWithName:@"ju_fragment"];
        if (!vertex || !fragment || !box.commandQueue) return 0;

        MTLRenderPipelineDescriptor *pipelineDescriptor = [[MTLRenderPipelineDescriptor alloc] init];
        pipelineDescriptor.vertexFunction = vertex;
        pipelineDescriptor.fragmentFunction = fragment;
        MTLRenderPipelineColorAttachmentDescriptor *attachment = pipelineDescriptor.colorAttachments[0];
        attachment.pixelFormat = box.layer.pixelFormat;
        attachment.blendingEnabled = YES;
        attachment.rgbBlendOperation = MTLBlendOperationAdd;
        attachment.alphaBlendOperation = MTLBlendOperationAdd;
        attachment.sourceRGBBlendFactor = MTLBlendFactorSourceAlpha;
        attachment.destinationRGBBlendFactor = MTLBlendFactorOneMinusSourceAlpha;
        attachment.sourceAlphaBlendFactor = MTLBlendFactorOne;
        attachment.destinationAlphaBlendFactor = MTLBlendFactorOneMinusSourceAlpha;
        box.pipeline = [box.device newRenderPipelineStateWithDescriptor:pipelineDescriptor error:&error];
        if (!box.pipeline) {
            fprintf(stderr, "justui: Metal pipeline creation failed: %s\n",
                    error.localizedDescription.UTF8String ?: "unknown error");
            return 0;
        }

        box.atlas = makeTexture(box.device, JU_ATLAS_SIZE, JU_ATLAS_SIZE, MTLPixelFormatR8Unorm);
        box.colorAtlas = makeTexture(box.device, JU_ATLAS_SIZE, JU_ATLAS_SIZE, MTLPixelFormatRGBA8Unorm);
        box.image = makeTexture(box.device, 1, 1, MTLPixelFormatRGBA8Unorm);
        if (!box.atlas || !box.colorAtlas || !box.image) return 0;
        const uint8_t transparent[4] = { 0, 0, 0, 0 };
        [box.image replaceRegion:MTLRegionMake2D(0, 0, 1, 1) mipmapLevel:0
                       withBytes:transparent bytesPerRow:sizeof(transparent)];

        MTLSamplerDescriptor *samplerDescriptor = [[MTLSamplerDescriptor alloc] init];
        samplerDescriptor.minFilter = MTLSamplerMinMagFilterLinear;
        samplerDescriptor.magFilter = MTLSamplerMinMagFilterLinear;
        samplerDescriptor.sAddressMode = MTLSamplerAddressModeClampToEdge;
        samplerDescriptor.tAddressMode = MTLSamplerAddressModeClampToEdge;
        box.sampler = [box.device newSamplerStateWithDescriptor:samplerDescriptor];
        if (!box.sampler) return 0;
        box.gpuReady = YES;
        return 1;
    }
}

void ju_gpu_deinit(JuWindow *window) {
    @autoreleasepool {
        JuWindowBox *box = boxFor(window);
        if (!box || ![NSThread isMainThread]) return;
        [box finishFrame];
        box.gpuReady = NO;
        box.pipeline = nil;
        box.sampler = nil;
        box.atlas = nil;
        box.colorAtlas = nil;
        box.image = nil;
        box.commandQueue = nil;
        box.device = nil;
        box.layer.device = nil;
    }
}

void ju_gpu_begin(JuWindow *window, uint32_t width, uint32_t height, float r, float g, float b, float a) {
    @autoreleasepool {
        JuWindowBox *box = boxFor(window);
        if (!box || !box.gpuReady || ![NSThread isMainThread] || width == 0 || height == 0) return;
        [box finishFrame];
        box.layer.drawableSize = CGSizeMake(width, height);
        box.drawable = [box.layer nextDrawable];
        if (!box.drawable) return;

        box.commandBuffer = [box.commandQueue commandBuffer];
        if (![box beginRenderPassWithLoadAction:MTLLoadActionClear clearColor:MTLClearColorMake(r, g, b, a)]) {
            [box finishFrame];
        }
    }
}

void ju_gpu_glyph(JuWindow *window, int colored, uint32_t x, uint32_t y, uint32_t width, uint32_t height, const uint8_t *data) {
    @autoreleasepool {
        JuWindowBox *box = boxFor(window);
        if (!box || !box.gpuReady || ![NSThread isMainThread] || !data || width == 0 || height == 0 ||
            x > JU_ATLAS_SIZE || y > JU_ATLAS_SIZE || width > JU_ATLAS_SIZE - x || height > JU_ATLAS_SIZE - y) return;
        NSUInteger channels = colored ? 4 : 1;
        id<MTLTexture> texture = colored ? box.colorAtlas : box.atlas;
        NSUInteger bytesPerRow = (NSUInteger)width * channels;
        [box uploadBytes:data
                  length:bytesPerRow * height
            bytesPerRow:bytesPerRow
                   width:width
                  height:height
                      to:texture
                      at:MTLOriginMake(x, y, 0)];
    }
}

int ju_gpu_image(JuWindow *window, uint32_t width, uint32_t height, const uint8_t *data) {
    JuWindowBox *box = boxFor(window);
    if (!box || !box.gpuReady || ![NSThread isMainThread] || !data || width == 0 || height == 0 || width > 8192 || height > 8192) return 0;
    @autoreleasepool {
        id<MTLTexture> image = makeTexture(box.device, width, height, MTLPixelFormatRGBA8Unorm);
        if (!image) return 0;
        [image replaceRegion:MTLRegionMake2D(0, 0, width, height) mipmapLevel:0
                   withBytes:data bytesPerRow:(NSUInteger)width * 4];
        box.image = image;
        return 1;
    }
}

void ju_gpu_draw(JuWindow *window, const JuInstance *instances, uint32_t count) {
    @autoreleasepool {
        JuWindowBox *box = boxFor(window);
        if (!box || !box.gpuReady || ![NSThread isMainThread] || !box.encoder || !instances || count == 0 ||
            count > SIZE_MAX / sizeof(JuInstance)) return;
        NSUInteger byteLength = (NSUInteger)count * sizeof(JuInstance);
        id<MTLBuffer> instanceBuffer = [box.device newBufferWithBytes:instances
                                                                 length:byteLength
                                                                options:MTLResourceStorageModeShared];
        if (!instanceBuffer) return;
        CGSize size = box.layer.drawableSize;
        float viewport[2] = { (float)size.width, (float)size.height };
        [box.encoder setVertexBuffer:instanceBuffer offset:0 atIndex:0];
        [box.encoder setVertexBytes:&viewport length:sizeof(viewport) atIndex:1];
        [box.encoder setFragmentTexture:box.image atIndex:2];
        [box.encoder drawPrimitives:MTLPrimitiveTypeTriangle vertexStart:0 vertexCount:6 instanceCount:count];
    }
}
