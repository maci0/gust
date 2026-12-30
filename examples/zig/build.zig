const std = @import("std");

pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});
    const tests = b.step("test", "Run the four independent tests");
    inline for (.{ "north", "east", "south", "west" }) |name| {
        const module = b.createModule(.{
            .root_source_file = b.path("src/" ++ name ++ ".zig"),
            .target = target,
            .optimize = optimize,
        });
        const exe = b.addExecutable(.{ .name = name, .root_module = module });
        b.installArtifact(exe);
        const test_exe = b.addTest(.{ .name = name ++ "-test", .root_module = module });
        tests.dependOn(&b.addRunArtifact(test_exe).step);
    }
}
