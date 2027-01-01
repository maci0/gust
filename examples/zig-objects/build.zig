const std = @import("std");

pub fn build(b: *std.Build) void {
    const optimize = b.standardOptimizeOption(.{});
    const app = b.createModule(.{
        .root_source_file = b.path("main.zig"),
        .target = b.graph.host,
        .optimize = optimize,
        .strip = true,
    });
    inline for (.{ "add", "mul" }) |name| {
        const obj = b.addObject(.{
            .name = name,
            .root_module = b.createModule(.{
                .root_source_file = b.path(name ++ ".zig"),
                .target = b.graph.host,
                .optimize = optimize,
                .strip = true,
            }),
        });
        app.addObjectFile(obj.getEmittedBin());
    }
    b.installArtifact(b.addExecutable(.{ .name = "calc", .root_module = app }));
}
