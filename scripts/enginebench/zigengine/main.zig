// Matched benchmark executable. See ../CONTRACT.md for the cross-engine ABI.
const std = @import("std");
const Io = std.Io;
const Allocator = std.mem.Allocator;
const wire = @import("wire.zig");
const cache = @import("cache.zig");
const worker = @import("worker.zig");
const coordinator = @import("coordinator.zig");

fn number(s: []const u8) !usize {
    if (s.len == 0) return error.ExpectedNumber;
    for (s) |c| if (!std.ascii.isDigit(c)) return error.ExpectedNumber;
    return std.fmt.parseUnsigned(usize, s, 10);
}

fn hashFile(alloc: Allocator, io: Io, path: []const u8, count: usize) !void {
    var digest: wire.Key = undefined;
    for (0..count) |i| {
        const bytes = try cache.readFile(alloc, io, .cwd(), path, std.math.maxInt(usize));
        defer alloc.free(bytes);
        const current = wire.hash(bytes);
        if (i != 0 and !std.mem.eql(u8, &current, &digest)) return error.FileChanged;
        digest = current;
    }
    try Io.File.stdout().writeStreamingAll(io, &digest);
}

fn gzip(out: *Io.Writer.Allocating, bytes: []const u8) !void {
    const flate = std.compress.flate;
    out.clearRetainingCapacity();
    var window: [flate.max_window_len]u8 = undefined;
    var compressor = try flate.Compress.init(&out.writer, &window, .gzip, .fastest);
    try compressor.writer.writeAll(bytes);
    try compressor.finish();
}

fn gzipFile(alloc: Allocator, io: Io, path: []const u8, count: usize) !void {
    const bytes = try cache.readFile(alloc, io, .cwd(), path, std.math.maxInt(usize));
    defer alloc.free(bytes);
    // Match the Go harness: reuse output capacity, start a fresh compressor.
    var out = try Io.Writer.Allocating.initCapacity(alloc, 1024);
    defer out.deinit();
    for (0..count) |_| try gzip(&out, bytes);
    try Io.File.stdout().writeStreamingAll(io, out.written());
}

pub fn main(init: std.process.Init) !void {
    const argv = try init.minimal.args.toSlice(init.arena.allocator());
    if (argv.len == 9 and std.mem.eql(u8, argv[1], "coordinator")) {
        return coordinator.run(init.gpa, init.io, .{
            .socket = argv[2],
            .project = argv[3],
            .client_cache = argv[4],
            .worker_exe = argv[5],
            .worker_cache = argv[6],
            .slots = try number(argv[7]),
            .jobs = try number(argv[8]),
        });
    }
    if (argv.len == 4) {
        const n = try number(argv[3]);
        if (std.mem.eql(u8, argv[1], "worker")) return worker.run(init.gpa, init.io, argv[2]);
        if (n == 0) return error.ExpectedPositiveCount;
        if (std.mem.eql(u8, argv[1], "hash")) return hashFile(init.gpa, init.io, argv[2], n);
        if (std.mem.eql(u8, argv[1], "gzip")) return gzipFile(init.gpa, init.io, argv[2], n);
    }
    return error.InvalidArguments;
}

test {
    _ = wire;
    _ = cache;
    _ = worker;
    _ = coordinator;
}

test "gzip resets the previous stream, including on empty input" {
    const a = std.testing.allocator;
    const flate = std.compress.flate;
    var out = try Io.Writer.Allocating.initCapacity(a, 1024);
    defer out.deinit();
    const large = try a.alloc(u8, 2 * flate.max_window_len + 1);
    defer a.free(large);
    for (large, 0..) |*byte, i| byte.* = @truncate(i);
    for ([_][]const u8{ large, "", "short", large }) |source| {
        try gzip(&out, source);
        var window: [flate.max_window_len]u8 = undefined;
        var stream: Io.Reader = .fixed(out.written());
        var decoder = flate.Decompress.init(&stream, .gzip, &window);
        const plain = try decoder.reader.allocRemaining(a, .limited(source.len + 1));
        defer a.free(plain);
        try std.testing.expectEqualSlices(u8, source, plain);
        try std.testing.expectEqual(0, stream.bufferedLen());
    }
}

test "the CLI accepts only nonempty decimal numbers" {
    try std.testing.expectEqual(17, try number("17"));
    try std.testing.expectEqual(0, try number("0"));
    for ([_][]const u8{ "", "-1", "1_0", "1.5", "9a" }) |s| try std.testing.expectError(error.ExpectedNumber, number(s));
}
