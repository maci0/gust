const std = @import("std");
const builtin = @import("builtin");

pub fn main() !void {
    const query = std.Target.Query.fromTarget(&builtin.target);
    const allocator = std.heap.page_allocator;
    std.debug.print("{s}\n{s}\n", .{
        try query.zigTriple(allocator),
        try query.serializeCpuAlloc(allocator),
    });
}
