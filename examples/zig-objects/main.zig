const std = @import("std");

extern fn add(a: u32, b: u32) u32;
extern fn mul(a: u32, b: u32) u32;

pub fn main() void {
    std.debug.print("{d}\n", .{mul(add(1, 5), 7)});
}
