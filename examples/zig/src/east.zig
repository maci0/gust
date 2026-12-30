const std = @import("std");
const compass = @import("compass.zig");
const direction = @embedFile("east.txt");

pub fn main() void {
    compass.announce(direction);
}

test "read direction" {
    try std.testing.expect(direction.len > 0);
}
