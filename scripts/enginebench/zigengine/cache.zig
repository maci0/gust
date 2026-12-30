const std = @import("std");
const Io = std.Io;
const Allocator = std.mem.Allocator;
const wire = @import("wire.zig");

// The immutable fixture uses regular files only. Check before opening to
// avoid blocking on a FIFO, reject links and allocate exactly the input size.
pub fn readFile(alloc: Allocator, io: Io, dir: Io.Dir, name: []const u8, limit: usize) ![]u8 {
    return readPrefixed(alloc, io, dir, name, 0, limit);
}

// Reserve room for the protocol header so the object can be read directly
// into its final cache record, including on a cold worker.
pub fn readPrefixed(alloc: Allocator, io: Io, dir: Io.Dir, name: []const u8, prefix: usize, limit: usize) ![]u8 {
    const info = try dir.statFile(io, name, .{ .follow_symlinks = false });
    if (info.kind != .file) return error.NotARegularFile;
    if (prefix > limit or info.size > limit - prefix) return error.FileTooLarge;
    const file = try dir.openFile(io, name, .{ .follow_symlinks = false });
    defer file.close(io);
    const data = try alloc.alloc(u8, prefix + @as(usize, @intCast(info.size)));
    errdefer alloc.free(data);
    if (try file.readPositionalAll(io, data[prefix..], 0) != info.size) return error.TruncatedFile;
    return data;
}

pub fn lookup(alloc: Allocator, io: Io, dir: Io.Dir, key: wire.Key) !?wire.Record {
    const name = std.fmt.bytesToHex(key, .lower);
    const raw = readFile(alloc, io, dir, &name, wire.max_response) catch |err| switch (err) {
        error.FileNotFound => return null,
        else => return err,
    };
    errdefer alloc.free(raw);
    return try wire.Record.decode(raw);
}

pub fn save(io: Io, dir: Io.Dir, key: wire.Key, record: wire.Record) !void {
    const name = std.fmt.bytesToHex(key, .lower);
    var tmp = try dir.createFileAtomic(io, &name, .{ .replace = true });
    defer tmp.deinit(io);
    try tmp.file.writeStreamingAll(io, record.raw);
    try tmp.replace(io);
}

test "cache publication replaces complete records and rejects corruption" {
    var tmp = std.testing.tmpDir(.{});
    defer tmp.cleanup();
    const io = std.testing.io;
    const a = std.testing.allocator;
    const key = wire.hash("source");
    try std.testing.expect(try lookup(a, io, tmp.dir, key) == null);
    for ([_][]const u8{ "first object", "another" }) |value| {
        const record = try wire.Record.encode(a, "reply", value);
        defer a.free(record.raw);
        try save(io, tmp.dir, key, record);
        const loaded = (try lookup(a, io, tmp.dir, key)).?;
        defer a.free(loaded.raw);
        try std.testing.expectEqualStrings(value, loaded.object);
    }
    try tmp.dir.writeFile(io, .{ .sub_path = &std.fmt.bytesToHex(key, .lower), .data = "bad" });
    try std.testing.expectError(error.InvalidRecord, lookup(a, io, tmp.dir, key));
}

test "prefixed reads reject links, directories and oversized data" {
    const io = std.testing.io;
    const a = std.testing.allocator;
    var tmp = std.testing.tmpDir(.{});
    defer tmp.cleanup();
    try tmp.dir.writeFile(io, .{ .sub_path = "file", .data = "hello" });
    try tmp.dir.symLink(io, "file", "link", .{});
    try std.testing.expectError(error.NotARegularFile, readFile(a, io, tmp.dir, "link", 8));
    try std.testing.expectError(error.NotARegularFile, readFile(a, io, tmp.dir, ".", 8));
    try std.testing.expectError(error.FileTooLarge, readPrefixed(a, io, tmp.dir, "file", 4, 8));
    const prefixed = try readPrefixed(a, io, tmp.dir, "file", 4, 9);
    defer a.free(prefixed);
    try std.testing.expectEqualStrings("hello", prefixed[4..]);
}
