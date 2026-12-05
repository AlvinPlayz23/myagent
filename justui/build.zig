const std = @import("std");

const MarkupMode = enum { dev, release };

pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});
    const symbols = b.option(bool, "symbols", "Retain symbols for inspecting example binaries") orelse false;
    const mode = b.option(MarkupMode, "markup", "Load and watch .jui files (dev), or compile them into static tables (release)") orelse .dev;
    if (target.result.os.tag != .linux) @panic("justui currently targets Linux/X11");

    const engine = b.addModule("justui", .{
        .root_source_file = b.path("src/justui.zig"),
        .target = target,
        .optimize = optimize,
        .link_libc = true,
        .strip = if (symbols) false else null,
    });
    engine.linkSystemLibrary("x11", .{});
    engine.linkSystemLibrary("gl", .{});
    engine.linkSystemLibrary("freetype2", .{});
    engine.linkSystemLibrary("harfbuzz", .{});
    engine.linkSystemLibrary("fribidi", .{});
    engine.linkSystemLibrary("libpng", .{});
    engine.linkSystemLibrary("librsvg-2.0", .{});
    engine.linkSystemLibrary("gtk+-3.0", .{});
    engine.linkSystemLibrary("atspi-2", .{});

    const test_step = b.step("test", "Run Zig tests, layout fixtures, and style diagnostics");
    test_step.dependOn(&b.addRunArtifact(b.addTest(.{ .root_module = engine })).step);

    const example_styles = b.addTest(.{
        .name = "example-styles",
        .root_module = exampleModule(b, engine, "examples/style_test.zig"),
    });
    test_step.dependOn(&b.addRunArtifact(example_styles).step);

    const invalid_style = b.addTest(.{
        .name = "invalid-style",
        .root_module = exampleModule(b, engine, "tests/invalid_style.zig"),
    });
    invalid_style.expect_errors = .{ .contains = "Example.jui:6:3: unknown class: 'hover:bg-blu-500'" };
    test_step.dependOn(&invalid_style.step);

    const invalid_markup = b.addTest(.{
        .name = "invalid-compiled-markup",
        .root_module = exampleModule(b, engine, "tests/invalid_markup.zig"),
    });
    invalid_markup.expect_errors = .{ .contains = "Broken.jui:2:17: unknown class" };
    test_step.dependOn(&invalid_markup.step);

    addMarkupExample(b, engine, mode, "counter", "Counter.jui", "Run the native markup counter");
    addMarkupExample(b, engine, mode, "dashboard", "Dashboard.jui", "Run the native grid dashboard");
    _ = addExample(b, engine, "primitives", "Run the native renderer demo");
    _ = addExample(b, engine, "chat", "Run the native Switchback chat demo");
}

fn addMarkupExample(b: *std.Build, engine: *std.Build.Module, mode: MarkupMode, name: []const u8, file: []const u8, description: []const u8) void {
    const markup = b.path(b.fmt("examples/{s}/{s}", .{ name, file }));
    const options = b.addOptions();
    options.addOption(bool, "compiled", mode == .release);
    const module = exampleModule(b, engine, b.fmt("examples/{s}/main.zig", .{name}));
    module.addOptions("markup_options", options);
    const run = addExampleModule(b, module, name, description);
    if (mode == .dev) {
        b.getInstallStep().dependOn(&b.addInstallFileWithDir(markup, .bin, file).step);
        if (b.args == null or b.args.?.len == 0) run.addFileArg(markup);
    }
}

fn addExample(b: *std.Build, engine: *std.Build.Module, name: []const u8, description: []const u8) *std.Build.Step.Run {
    return addExampleModule(b, exampleModule(b, engine, b.fmt("examples/{s}/main.zig", .{name})), name, description);
}

fn addExampleModule(b: *std.Build, module: *std.Build.Module, name: []const u8, description: []const u8) *std.Build.Step.Run {
    const exe = b.addExecutable(.{ .name = name, .root_module = module });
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
        .strip = engine.strip,
        .imports = &.{.{ .name = "justui", .module = engine }},
    });
}
