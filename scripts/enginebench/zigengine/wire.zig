// Wire formats shared with Gust's real shim and the Go benchmark worker.
const std = @import("std");
const Io = std.Io;
const Allocator = std.mem.Allocator;
const eql = std.mem.eql;

pub const max_source = 16 << 20;
pub const max_response = 64 << 20;
pub const max_request = 4 << 20;
pub const max_reply = 32 << 20;
pub const Key = [32]u8;

pub fn hash(data: []const u8) Key {
    var out: Key = undefined;
    std.crypto.hash.sha2.Sha256.hash(data, &out, .{});
    return out;
}

fn get32(bytes: []const u8) u32 {
    return std.mem.readInt(u32, bytes[0..4], .little);
}

// Only EOF between frames may terminate a persistent worker.
pub fn readFrame(in: *Io.Reader, alloc: Allocator, max: usize) !?[]u8 {
    var header: [4]u8 = undefined;
    switch (try in.readSliceShort(&header)) {
        0 => return null,
        4 => {},
        else => return error.TruncatedHeader,
    }
    const n = get32(&header);
    if (n > max) return error.OversizedFrame;
    return try in.readAllocAll(alloc, n);
}

pub fn writeFrame(out: *Io.Writer, prefix: []const u8, body: []const u8) !void {
    try out.writeInt(u32, @intCast(prefix.len + body.len), .little);
    try out.writeAll(prefix);
    try out.writeAll(body);
    try out.flush();
}

pub fn sourceName(request: []const u8, project: []const u8) ![]const u8 {
    var fields = std.mem.splitScalar(u8, request, 0);
    if (!eql(u8, fields.next() orelse return error.BadRequest, project)) return error.BadRequest;
    if (!eql(u8, fields.next() orelse return error.BadRequest, "build-obj")) return error.BadRequest;
    const name = fields.next() orelse return error.BadRequest;
    const tail = std.mem.cutPrefix(u8, name, "unit") orelse return error.BadRequest;
    const digits = std.mem.cutSuffix(u8, tail, ".zig") orelse return error.BadRequest;
    if (digits.len == 0) return error.BadRequest;
    for (digits) |c| if (!std.ascii.isDigit(c)) return error.BadRequest;
    if (!eql(u8, fields.next() orelse return error.BadRequest, "--listen=-")) return error.BadRequest;
    if (fields.next() != null) return error.BadRequest;
    return name;
}

pub fn emitDigest(reply: []const u8) ![32]u8 {
    var bytes = reply;
    var version = false;
    var digest: ?[32]u8 = null;
    while (bytes.len >= 8) {
        const tag = get32(bytes);
        const len = get32(bytes[4..]);
        bytes = bytes[8..];
        if (len > bytes.len) return error.TruncatedMessage;
        const body = bytes[0..len];
        bytes = bytes[len..];
        switch (tag) {
            0 => {
                if (version or !eql(u8, body, "0.17.1")) return error.WrongCompiler;
                version = true;
            },
            2 => {
                if (digest != null or len != 17) return error.BadDigest;
                digest = std.fmt.bytesToHex(body[1..17].*, .lower);
            },
            1 => {
                if (!version or bytes.len != 0 or !eql(u8, body, &@as([8]u8, @splat(0)))) return error.CompileFailed;
                return digest orelse error.MissingDigest;
            },
            else => {},
        }
    }
    return error.NoCompilerReply;
}

pub const Record = struct {
    raw: []const u8,
    reply: []const u8,
    object: []const u8,

    pub fn encode(alloc: Allocator, reply: []const u8, object: []const u8) !Record {
        if (reply.len == 0 or reply.len > max_reply or object.len == 0 or object.len > max_response - 36 - reply.len)
            return error.InvalidRecord;
        const raw = try alloc.alloc(u8, 36 + reply.len + object.len);
        errdefer alloc.free(raw);
        @memcpy(raw[36 + reply.len ..], object);
        return finish(raw, reply);
    }

    pub fn finish(raw: []u8, reply: []const u8) !Record {
        if (reply.len == 0 or reply.len > max_reply or raw.len <= 36 + reply.len or raw.len > max_response)
            return error.InvalidRecord;
        std.mem.writeInt(u32, raw[32..36], @intCast(reply.len), .little);
        @memcpy(raw[36..][0..reply.len], reply);
        raw[0..32].* = hash(raw[32..]);
        return .{ .raw = raw, .reply = raw[36..][0..reply.len], .object = raw[36 + reply.len ..] };
    }

    pub fn decode(raw: []const u8) !Record {
        if (raw.len < 38 or raw.len > max_response) return error.InvalidRecord;
        const n = get32(raw[32..]);
        if (n == 0 or n > max_reply or n >= raw.len - 36) return error.InvalidRecord;
        if (!eql(u8, raw[0..32], &hash(raw[32..]))) return error.CorruptRecord;
        return .{ .raw = raw, .reply = raw[36..][0..n], .object = raw[36 + n ..] };
    }
};

test "only accept a complete four-field shim request with a unit basename" {
    const valid = "/project\x00build-obj\x00unit003.zig\x00--listen=-";
    try std.testing.expectEqualStrings("unit003.zig", try sourceName(valid, "/project"));
    try std.testing.expectError(error.BadRequest, sourceName(valid, "/elsewhere"));
    for ([_][]const u8{ valid ++ "\x00", valid ++ "x", "/project\x00build-obj\x00unit.zig\x00--listen=-", "/project\x00build-obj\x00unit/1.zig\x00--listen=-", "/project\x00build-exe\x00unit1.zig\x00--listen=-", "/project\x00build-obj\x00unit1.zig\x00--listen=-\x00next" }) |s|
        try std.testing.expectError(error.BadRequest, sourceName(s, "/project"));
}

test "record checksum and lengths cover both reply and object" {
    const a = std.testing.allocator;
    const r = try Record.encode(a, "abc", "object");
    defer a.free(r.raw);
    const decoded = try Record.decode(r.raw);
    try std.testing.expectEqualStrings("abc", decoded.reply);
    try std.testing.expectEqualStrings("object", decoded.object);
    const raw = try a.dupe(u8, r.raw);
    defer a.free(raw);
    raw[raw.len - 1] ^= 1;
    try std.testing.expectError(error.CorruptRecord, Record.decode(raw));
    raw[32] = 9;
    try std.testing.expectError(error.InvalidRecord, Record.decode(raw));
    try std.testing.expectError(error.InvalidRecord, Record.encode(a, "abc", ""));
}

test "reject a truncated length or body and distinguish a clean EOF" {
    const a = std.testing.allocator;
    var empty: Io.Reader = .fixed("");
    try std.testing.expect(try readFrame(&empty, a, 10) == null);
    var short: Io.Reader = .fixed("\x04\x00");
    try std.testing.expectError(error.TruncatedHeader, readFrame(&short, a, 10));
    var long: Io.Reader = .fixed("\x0b\x00\x00\x00");
    try std.testing.expectError(error.OversizedFrame, readFrame(&long, a, 10));
    var partial: Io.Reader = .fixed("\x04\x00\x00\x00abc");
    try std.testing.expectError(error.EndOfStream, readFrame(&partial, a, 10));
}

test "the compiler must finish the matching version and digest with no errors" {
    const version = "\x00\x00\x00\x00\x06\x00\x00\x000.17.1";
    const digest = "\x02\x00\x00\x00\x11\x00\x00\x00\x01" ++
        "\xab\xcd\xef\x01\x23\x45\x67\x89\xab\xcd\xef\x01\x23\x45\x67\x89";
    const end = "\x01\x00\x00\x00\x08\x00\x00\x00" ++
        "\x00\x00\x00\x00\x00\x00\x00\x00";
    const reply = version ++ digest ++ end;
    const actual = try emitDigest(reply);
    try std.testing.expectEqualStrings("abcdef0123456789abcdef0123456789", &actual);
    try std.testing.expectError(error.WrongCompiler, emitDigest(version[0 .. version.len - 1] ++ "0" ++ digest ++ end));
    try std.testing.expectError(error.CompileFailed, emitDigest(digest ++ end));
    try std.testing.expectError(error.MissingDigest, emitDigest(version ++ end));
    try std.testing.expectError(error.BadDigest, emitDigest(version ++ digest ++ digest ++ end));
    try std.testing.expectError(error.CompileFailed, emitDigest(reply ++ end));
    try std.testing.expectError(error.CompileFailed, emitDigest(reply[0 .. reply.len - 1] ++ "\x01"));
    try std.testing.expectError(error.TruncatedMessage, emitDigest(reply[0 .. reply.len - 1]));
}

test "persistent transport keeps frame boundaries and cache flags intact" {
    const a = std.testing.allocator;
    var output: Io.Writer.Allocating = .init(a);
    defer output.deinit();
    try writeFrame(&output.writer, &.{0}, "first");
    try writeFrame(&output.writer, &.{1}, "next");
    var input: Io.Reader = .fixed(output.written());
    for ([_][]const u8{ "\x00first", "\x01next" }) |want| {
        const got = (try readFrame(&input, a, 6)).?;
        defer a.free(got);
        try std.testing.expectEqualStrings(want, got);
    }
    try std.testing.expect(try readFrame(&input, a, 6) == null);
}
