const std = @import("std");
const c = @cImport({ @cInclude("X11/Xlib.h"); @cInclude("GL/gl.h"); @cInclude("GL/glx.h"); });
const api = @import("render/renderer.zig");
fn pixel(x: c.GLint, y: c.GLint) ![4]u8 { var out: [4]u8 = .{0,0,0,0}; c.glReadPixels(x,y,1,1,c.GL_RGBA,c.GL_UNSIGNED_BYTE,&out); if(c.glGetError()!=c.GL_NO_ERROR)return error.ReadFailed; return out; }
fn expectColor(p: [4]u8, r: u8, g: u8, b: u8) !void { if(p[0]<r or p[1]<g or p[2]<b)return error.PixelMismatch; }
pub fn main() !void {
 const d=c.XOpenDisplay(null) orelse return error.NoXDisplay; defer _=c.XCloseDisplay(d);
 const attrs=[_]c_int{c.GLX_X_RENDERABLE,1,c.GLX_DRAWABLE_TYPE,c.GLX_PBUFFER_BIT,c.GLX_RENDER_TYPE,c.GLX_RGBA_BIT,c.GLX_RED_SIZE,8,c.GLX_GREEN_SIZE,8,c.GLX_BLUE_SIZE,8,c.GLX_ALPHA_SIZE,8,c.None}; var count:c_int=0;
 const cfgs=c.glXChooseFBConfig(d,c.XDefaultScreen(d),&attrs,&count) orelse return error.NoFramebufferConfig; defer _=c.XFree(@ptrCast(cfgs)); if(count==0)return error.NoFramebufferConfig;
 const ctx=c.glXCreateNewContext(d,cfgs[0],c.GLX_RGBA_TYPE,null,c.True) orelse return error.NoGlContext; defer c.glXDestroyContext(d,ctx);
 const pbattrs=[_]c_int{c.GLX_PBUFFER_WIDTH,64,c.GLX_PBUFFER_HEIGHT,64,c.None}; const pb=c.glXCreatePbuffer(d,cfgs[0],&pbattrs); if(pb==0)return error.NoPbuffer; defer c.glXDestroyPbuffer(d,pb); if(c.glXMakeCurrent(d,pb,ctx)==0)return error.MakeCurrentFailed; defer _=c.glXMakeCurrent(d,0,null);
 var r=try api.Renderer.init(std.heap.page_allocator); defer r.deinit(); r.begin(64,64,.{.r=0,.g=0,.b=0,.a=1});
 try r.rect(.{.x=4,.y=4,.w=16,.h=16},.{.fill=api.Color.rgb(0xff0000)},null);
 const sdf=[_]u8{255}; r.uploadGlyph(0,0,1,1,&sdf); try r.glyph(.{.x=24,.y=4,.w=8,.h=8},.{.x=0,.y=0,.w=1.0/1024.0,.h=1.0/1024.0},api.Color.rgb(0x00ff00),null);
 const blue=[_]u8{0,0,255,255}; try r.uploadRGBA(1,1,&blue); try r.image(.{.x=4,.y=28,.w=16,.h=16},.{.x=0,.y=0,.w=1,.h=1},api.Color.rgb(0xffffff),null);
 try r.triangle(.{.x=28,.y=28},.{.x=48,.y=28},.{.x=38,.y=48},api.Color.rgb(0xffff00),null); r.flush(); c.glFinish();
 try expectColor(try pixel(8,50),200,0,0); try expectColor(try pixel(28,56),0,200,0); try expectColor(try pixel(8,28),0,0,200); try expectColor(try pixel(38,30),200,200,0);
 if(c.glGetError()!=c.GL_NO_ERROR)return error.RendererOpenGlError; std.debug.print("OpenGL renderer smoke test passed\\n",.{});
}
