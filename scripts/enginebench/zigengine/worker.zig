const std = @import("std");
const Io = std.Io;
const Allocator = std.mem.Allocator;
const wire = @import("wire.zig");
const cache = @import("cache.zig");

const command = [_][]const u8{
    "zig",         "build-obj", "-Odebug",         "-target", "x86_64-linux-musl",
    "-mcpu",       "baseline",  "-Mroot=unit.zig", "--name",  "unit",
    "--cache-dir", "cache",     "--build-root",    ".",       "--listen=-",
};

pub fn closeInput(io: Io, child: *std.process.Child) void {
    child.stdin.?.close(io);
    child.stdin = null;
}

fn compile(alloc: Allocator, io: Io, dir: Io.Dir, source: []const u8) !wire.Record {
    var nonce: [16]u8 = undefined;
    io.random(&nonce);
    const work = "work-" ++ std.fmt.bytesToHex(nonce, .lower);
    try dir.createDir(io, work, .default_dir);
    defer dir.deleteTree(io, work) catch |err| std.log.err("work directory cleanup: {t}", .{err});
    const cwd = try dir.openDir(io, work, .{});
    defer cwd.close(io);
    try cwd.writeFile(io, .{ .sub_path = "unit.zig", .data = source });
    var child = try std.process.spawn(io, .{
        .argv = &command,
        .cwd = .{ .dir = cwd },
        .stdin = .pipe,
        .stdout = .pipe,
    });
    defer child.kill(io);
    var input: [16]u8 = @splat(0);
    input[0] = 1;
    try child.stdin.?.writeStreamingAll(io, &input);
    closeInput(io, &child);
    var buffer: [8192]u8 = undefined;
    var pipe = child.stdout.?.readerStreaming(io, &buffer);
    const reply = try pipe.interface.allocRemaining(alloc, .limited(wire.max_reply));
    defer alloc.free(reply);
    if (!(try child.wait(io)).success()) return error.CompilerExited;
    const digest = try wire.emitDigest(reply);
    const path = "cache/o/" ++ digest ++ "/unit.o";
    const record = try cache.readPrefixed(alloc, io, cwd, path, 36 + reply.len, wire.max_response - 1);
    errdefer alloc.free(record);
    return wire.Record.finish(record, reply);
}

pub fn run(allocator: Allocator, io: Io, cache_path: []const u8) !void {
    const store = try Io.Dir.openDirAbsolute(io, cache_path, .{});
    defer store.close(io);
    var rbuf: [8192]u8 = undefined;
    var wbuf: [8192]u8 = undefined;
    var input = Io.File.stdin().readerStreaming(io, &rbuf);
    var output = Io.File.stdout().writerStreaming(io, &wbuf);
    var arena = std.heap.ArenaAllocator.init(allocator);
    defer arena.deinit();
    const alloc = arena.allocator();
    while (try wire.readFrame(&input.interface, alloc, 32 + wire.max_source)) |frame| {
        defer _ = arena.reset(.retain_capacity);
        if (frame.len < 32) return error.BadWorkerRequest;
        const key = frame[0..32].*;
        const source = frame[32..];
        if (!std.mem.eql(u8, &key, &wire.hash(source))) return error.KeyMismatch;
        const cached = try cache.lookup(alloc, io, store, key);
        const result = cached orelse blk: {
            const record = try compile(alloc, io, store, source);
            try cache.save(io, store, key, record);
            break :blk record;
        };
        if (result.raw.len >= wire.max_response) return error.OversizedResponse;
        try wire.writeFrame(&output.interface, &.{@intFromBool(cached != null)}, result.raw);
    }
}

test "a real compile returns a verified ELF and removes the scratch directory" {
    const a = std.testing.allocator;
    const io = std.testing.io;
    var tmp = std.testing.tmpDir(.{ .iterate = true });
    defer tmp.cleanup();
    const result = try compile(a, io, tmp.dir, "export fn gust_bench() usize { return 42; }\n");
    defer a.free(result.raw);
    const record = try wire.Record.decode(result.raw);
    _ = try wire.emitDigest(record.reply);
    try std.testing.expect(std.mem.startsWith(u8, record.object, "\x7fELF"));
    var entries = tmp.dir.iterate();
    try std.testing.expect(try entries.next(io) == null);
}
