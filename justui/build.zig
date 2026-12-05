const std = @import("std");

pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});
    if (target.result.os.tag != .linux) @panic("justui currently targets Linux/X11");

    const engine = b.addModule("justui", .{
        .root_source_file = b.path("src/justui.zig"),
        .target = target,
        .optimize = optimize,
        .link_libc = true,
    });
    engine.linkSystemLibrary("x11", .{});
    engine.linkSystemLibrary("gl", .{});
    engine.linkSystemLibrary("freetype2", .{});

    const tests = b.addRunArtifact(b.addTest(.{ .root_module = engine }));
    b.step("test", "Run Zig unit tests and upstream layout fixtures").dependOn(&tests.step);

    const markup = b.path("examples/counter/Counter.jui");
    b.getInstallStep().dependOn(&b.addInstallFileWithDir(markup, .bin, "Counter.jui").step);
    const counter = addExample(b, engine, "counter", "Run the native markup counter");
    if (b.args == null or b.args.?.len == 0) counter.addFileArg(markup);
    _ = addExample(b, engine, "primitives", "Run the native renderer demo");
}

fn addExample(b: *std.Build, engine: *std.Build.Module, name: []const u8, description: []const u8) *std.Build.Step.Run {
    const exe = b.addExecutable(.{
        .name = name,
        .root_module = b.createModule(.{
            .root_source_file = b.path(b.fmt("examples/{s}/main.zig", .{name})),
            .target = engine.resolved_target,
            .optimize = engine.optimize,
            .imports = &.{.{ .name = "justui", .module = engine }},
        }),
    });
    b.installArtifact(exe);
    const run = b.addRunArtifact(exe);
    if (b.args) |args| run.addArgs(args);
    b.step(b.fmt("run-{s}", .{name}), description).dependOn(&run.step);
    return run;
}
