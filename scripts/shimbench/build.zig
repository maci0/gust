const std = @import("std");

pub fn build(b: *std.Build) void {
    const count = b.option(usize, "count", "Number of independent compiler calls") orelse 64;
    for (0..count) |i| {
        const obj = b.addObject(.{
            .name = b.fmt("unit-{d}", .{i}),
            .root_module = b.createModule(.{
                .root_source_file = b.path("unit.zig"),
                .target = b.graph.host,
            }),
        });
        _ = obj.getEmittedBin();
        b.getInstallStep().dependOn(&obj.step);
    }
}
