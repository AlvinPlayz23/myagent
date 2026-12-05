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

    const test_step = b.step("test", "Run Zig tests, layout fixtures, and style diagnostics");
    test_step.dependOn(&b.addRunArtifact(b.addTest(.{ .root_module = engine })).step);

    const counter_styles = b.addTest(.{
        .name = "counter-styles",
        .root_module = exampleModule(b, engine, "examples/counter/style_test.zig"),
    });
    test_step.dependOn(&b.addRunArtifact(counter_styles).step);

    const invalid_style = b.addTest(.{
        .name = "invalid-style",
        .root_module = exampleModule(b, engine, "tests/invalid_style.zig"),
    });
    invalid_style.expect_errors = .{ .contains = "Example.jui:6:3: unknown class: 'hover:bg-blu-500'" };
    test_step.dependOn(&invalid_style.step);

    const markup = b.path("examples/counter/Counter.jui");
    b.getInstallStep().dependOn(&b.addInstallFileWithDir(markup, .bin, "Counter.jui").step);
    const counter = addExample(b, engine, "counter", "Run the native markup counter");
    if (b.args == null or b.args.?.len == 0) counter.addFileArg(markup);
    _ = addExample(b, engine, "primitives", "Run the native renderer demo");
}

fn addExample(b: *std.Build, engine: *std.Build.Module, name: []const u8, description: []const u8) *std.Build.Step.Run {
    const exe = b.addExecutable(.{
        .name = name,
        .root_module = exampleModule(b, engine, b.fmt("examples/{s}/main.zig", .{name})),
    });
    b.installArtifact(exe);
    const run = b.addRunArtifact(exe);
    if (b.args) |args| run.addArgs(args);
    b.step(b.fmt("run-{s}", .{name}), description).dependOn(&run.step);
    return run;
}

fn exampleModule(b: *std.Build, engine: *std.Build.Module, path: []const u8) *std.Build.Module {
    return b.createModule(.{
        .root_source_file = b.path(path),
        .target = engine.resolved_target,
        .optimize = engine.optimize,
        .imports = &.{.{ .name = "justui", .module = engine }},
    });
}
