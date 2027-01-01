const std = @import("std");

pub fn build(b: *std.Build) void {
    const opt = b.standardOptimizeOption(.{});
    const host = b.graph.host;
    const shared = b.createModule(.{ .root_source_file = b.path("shared.zig") });
    const extra = b.option(bool, "extra", "Import another module") orelse false;
    const options = b.addOptions();
    options.addOption(u8, "value", b.option(u8, "value", "Build option") orelse 1);
    const generator = b.addExecutable(.{
        .name = "generator",
        .root_module = b.createModule(.{ .root_source_file = b.path("generator.zig"), .target = host, .optimize = opt, .strip = true }),
    });
    const run = b.addRunArtifact(generator);
    const generated = b.createModule(.{ .root_source_file = run.captureStdOut(.{ .basename = "generated.zig" }) });
    for (0..SIZE) |i| {
        const name = b.fmt("part{d}", .{i});
        const m = b.createModule(.{
            .root_source_file = b.path(b.fmt("{s}.zig", .{name})),
            .target = host,
            .optimize = opt,
            .strip = true,
        });
        m.addImport("shared", shared);
        if (i == 0) {
            m.addImport("generated", generated);
            m.addOptions("options", options);
            m.addImport("local", b.dependency("local", .{}).module("value"));
            m.addImport("fetched", b.dependency("fetched", .{}).module("value"));
            if (extra) m.addImport("extra", b.createModule(.{ .root_source_file = b.path("extra.zig") }));
        }
        b.installArtifact(b.addExecutable(.{ .name = name, .root_module = m }));
    }

    const consumer = b.createModule(.{ .root_source_file = b.path("consumer.zig"), .target = host, .optimize = opt, .strip = true });
    const c = b.createModule(.{ .root_source_file = b.path("capp.zig"), .target = host, .optimize = opt, .strip = true, .link_libc = true });
    c.addCSourceFile(.{ .file = b.path("helper.c") });
    c.linkSystemLibrary("m", .{ .use_pkg_config = .no });
    b.installArtifact(b.addExecutable(.{ .name = "capp", .root_module = c }));
    const lib_target = b.resolveTargetQuery(.{ .cpu_arch = .x86_64, .os_tag = .linux, .abi = .gnu });
    inline for (.{ "fixed", "dynamic" }, .{ .static, .dynamic }) |name, linkage| {
        const lib = b.addLibrary(.{
            .name = name,
            .linkage = linkage,
            .root_module = b.createModule(.{ .root_source_file = b.path(name ++ ".zig"), .target = lib_target, .optimize = opt, .strip = true }),
        });
        b.installArtifact(lib);
        if (linkage == .dynamic) {
            consumer.addObjectFile(lib.getEmittedBin());
            consumer.addRPathSpecial("$ORIGIN/../lib");
        } else consumer.linkLibrary(lib);
    }
    b.installArtifact(b.addExecutable(.{ .name = "consumer", .root_module = consumer }));
    const gap = b.createModule(.{ .root_source_file = b.path("computed.zig"), .target = host, .optimize = opt, .strip = true });
    b.installArtifact(b.addExecutable(.{ .name = "computed", .root_module = gap }));

    const tests = b.addTest(.{ .name = "unit", .root_module = b.createModule(.{
        .root_source_file = b.path("tests.zig"),
        .target = host,
        .optimize = opt,
        .strip = true,
    }) });
    b.step("test", "Run unit tests").dependOn(&b.addRunArtifact(tests).step);
}
