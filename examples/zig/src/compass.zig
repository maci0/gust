const std = @import("std");

pub fn announce(comptime name: []const u8) void {
    std.debug.print("{s}\n", .{std.mem.trimEnd(u8, name, "\n")});
}
