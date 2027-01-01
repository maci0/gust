const std = @import("std");

pub fn main(init: std.process.Init) !void {
    const arena = init.arena.allocator();
    const args = try init.minimal.args.toSlice(arena);
    if (args.len != 2) return error.ExpectedOutput;
    const cwd = std.Io.Dir.cwd();
    const first = try cwd.readFileAlloc(init.io, "first.o", arena, .limited(1 << 20));
    const replay = try cwd.readFileAlloc(init.io, "replay.o", arena, .limited(1 << 20));
    if (first.len == 0 or !std.mem.eql(u8, first, replay)) return error.ObjectMismatch;
    try cwd.writeFile(init.io, .{ .sub_path = args[1], .data = replay });
}
