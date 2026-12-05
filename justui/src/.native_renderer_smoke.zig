const std = @import("std");
const c = @cImport({ @cInclude("X11/Xlib.h"); @cInclude("GL/gl.h"); @cInclude("GL/glx.h"); @cInclude("GL/glxext.h"); });
const api = @import("render/renderer.zig");
const CreateContext = *const fn (?*c.Display, c.GLXFBConfig, c.GLXContext, c.Bool, [*c]const c_int) callconv(.c) c.GLXContext;
fn pixel(x: c.GLint, y: c.GLint) ![4]u8 { var out: [4]u8 = .{0,0,0,0}; c.glReadPixels(x,y,1,1,c.GL_RGBA,c.GL_UNSIGNED_BYTE,&out); if(c.glGetError()!=c.GL_NO_ERROR)return error.ReadFailed; return out; }
fn expectColor(p: [4]u8, r: u8, g: u8, b: u8) !void { if(p[0]<r or p[1]<g or p[2]<b)return error.PixelMismatch; }
pub fn main() !void {
 const d=c.XOpenDisplay(null) orelse return error.NoXDisplay; defer _=c.XCloseDisplay(d); const screen=c.XDefaultScreen(d);
 var fbattrs=[_]c_int{c.GLX_X_RENDERABLE,1,c.GLX_DRAWABLE_TYPE,c.GLX_WINDOW_BIT,c.GLX_RENDER_TYPE,c.GLX_RGBA_BIT,c.GLX_X_VISUAL_TYPE,c.GLX_TRUE_COLOR,c.GLX_RED_SIZE,8,c.GLX_GREEN_SIZE,8,c.GLX_BLUE_SIZE,8,c.GLX_ALPHA_SIZE,8,c.None}; var count:c_int=0;
 const configs=c.glXChooseFBConfig(d,screen,&fbattrs,&count) orelse return error.NoFramebufferConfig; defer _=c.XFree(@ptrCast(configs)); if(count==0)return error.NoFramebufferConfig;
 const visual=c.glXGetVisualFromFBConfig(d,configs[0]) orelse return error.NoVisual; defer _=c.XFree(@ptrCast(visual)); const cmap=c.XCreateColormap(d,c.XRootWindow(d,screen),visual.*.visual,c.AllocNone); if(cmap==0)return error.NoColormap; defer _=c.XFreeColormap(d,cmap);
 var winattrs:c.XSetWindowAttributes=std.mem.zeroes(c.XSetWindowAttributes); winattrs.colormap=cmap; const win=c.XCreateWindow(d,c.XRootWindow(d,screen),0,0,64,64,0,visual.*.depth,c.InputOutput,visual.*.visual,c.CWColormap,&winattrs); if(win==0)return error.NoWindow; defer _=c.XDestroyWindow(d,win); _=c.XMapWindow(d,win); _=c.XSync(d,c.False);
 const proc=c.glXGetProcAddressARB("glXCreateContextAttribsARB"); if(proc==null)return error.NoCoreContextCreator; const create:CreateContext=@ptrCast(proc); const ctxattrs=[_]c_int{c.GLX_CONTEXT_MAJOR_VERSION_ARB,3,c.GLX_CONTEXT_MINOR_VERSION_ARB,3,c.GLX_CONTEXT_PROFILE_MASK_ARB,c.GLX_CONTEXT_CORE_PROFILE_BIT_ARB,c.None}; const ctx=create(d,configs[0],null,c.True,&ctxattrs) orelse return error.NoGlContext; defer c.glXDestroyContext(d,ctx); if(c.glXMakeCurrent(d,win,ctx)==0)return error.MakeCurrentFailed;
 var major:c.GLint=0; var minor:c.GLint=0; var profile:c.GLint=0; c.glGetIntegerv(c.GL_MAJOR_VERSION,&major); c.glGetIntegerv(c.GL_MINOR_VERSION,&minor); c.glGetIntegerv(c.GL_CONTEXT_PROFILE_MASK,&profile); if(major<3 or (major==3 and minor<3) or (profile & c.GL_CONTEXT_CORE_PROFILE_BIT)==0)return error.WrongGlProfile;
 var r=try api.Renderer.init(std.heap.page_allocator); defer r.deinit(); r.begin(64,64,.{.r=0,.g=0,.b=0,.a=1}); try r.rect(.{.x=4,.y=4,.w=16,.h=16},.{.fill=api.Color.rgb(0xff0000)},null);
 const sdf=[_]u8{255,255,0,0}; r.uploadGlyph(0,0,2,2,&sdf); try r.glyph(.{.x=24,.y=4,.w=8,.h=8},.{.x=0,.y=0,.w=2.0/1024.0,.h=2.0/1024.0},api.Color.rgb(0x00ff00),null);
 const image=[_]u8{255,0,0,255,255,0,0,255,0,0,255,255,0,0,255,255}; try r.uploadRGBA(2,2,&image); try r.image(.{.x=4,.y=28,.w=16,.h=16},.{.x=0,.y=0,.w=1,.h=1},api.Color.rgb(0xffffff),null);
 try r.triangle(.{.x=28,.y=28},.{.x=48,.y=28},.{.x=38,.y=48},api.Color.rgb(0xffff00),null); r.flush(); c.glFinish(); try expectColor(try pixel(8,50),200,0,0); try expectColor(try pixel(28,58),0,200,0); try expectColor(try pixel(8,33),200,0,0); try expectColor(try pixel(8,23),0,0,200); try expectColor(try pixel(38,30),200,200,0);
 r.begin(64,64,.{.r=0,.g=0,.b=0,.a=1}); for(0..10_000) |i| { try r.rect(.{.x=@floatFromInt(i%64),.y=@floatFromInt((i/64)%64),.w=1,.h=1},.{.fill=api.Color.rgb(0xffffff)},null); } r.flush(); c.glFinish(); if(c.glGetError()!=c.GL_NO_ERROR)return error.RendererOpenGlError; std.debug.print("OpenGL 3.3 core smoke test passed\n",.{});
}
