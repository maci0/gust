// Mirrors internal/zig/fingerprint.go for the toolbench measurement only.
const std = @import("std");
const Dir = std.Io.Dir;
const Hash = std.crypto.hash.sha2.Sha256;
const Text = []const u8;
const cwd = Dir.cwd();

const Entry = struct {
    name: Text,
    directory: bool,

    fn before(_: void, x: Entry, y: Entry) bool {
        return std.mem.lessThan(u8, x.name, y.name);
    }
};

const Tool = struct {
    io: std.Io,
    alloc: std.mem.Allocator,
    exe: Text,
    lib: Text,
    buffer: []u8,

    fn skip(name: Text) bool {
        for ([_]Text{ "libc", "libcxx", "libcxxabi", "libtsan", "libunwind" }) |dir| {
            if (std.mem.eql(u8, name, dir)) return true;
        }
        return false;
    }

    // Go's os.FileMode places the special mode bits above the low 9 bits.
    fn goMode(p: std.Io.File.Permissions) u32 {
        const mode = p.toMode();
        var result: u32 = mode & 0o777;
        if (mode & 0o4000 != 0) result |= 1 << 23;
        if (mode & 0o2000 != 0) result |= 1 << 22;
        if (mode & 0o1000 != 0) result |= 1 << 20;
        return result;
    }

    fn file(self: Tool, h: *Hash, name: Text, path: Text, comptime contents: bool) !void {
        const st = try cwd.statFile(self.io, path, .{ .follow_symlinks = false });
        if (st.kind != .file) return error.NonRegular;
        h.update(name);
        h.update("\x00");
        var text: [128]u8 = undefined;
        if (!contents) {
            h.update(try std.fmt.bufPrint(&text, "{d}/{d}/{d}/{d}\n", .{
                st.size, goMode(st.permissions), st.mtime.toNanoseconds(), st.ctime.toNanoseconds(),
            }));
            return;
        }
        h.update(try std.fmt.bufPrint(&text, "{d}\x00", .{st.size}));
        const f = try cwd.openFile(self.io, path, .{});
        defer f.close(self.io);
        var bytes: u64 = 0;
        while (true) {
            const n = f.readStreaming(self.io, &.{self.buffer}) catch |e| switch (e) {
                error.EndOfStream => break,
                else => return e,
            };
            h.update(self.buffer[0..n]);
            bytes += n;
        }
        if (bytes != st.size) return error.ToolchainChanged;
    }

    fn tree(self: Tool, h: *Hash, name: Text, path: Text, comptime contents: bool) !void {
        var entries: std.ArrayList(Entry) = .empty;
        {
            const dir = try cwd.openDir(self.io, path, .{ .iterate = true });
            defer dir.close(self.io);
            var it = dir.iterateAssumeFirstIteration();
            while (try it.next(self.io)) |entry| {
                if (entry.kind != .file and entry.kind != .directory) return error.NonRegular;
                if (entry.kind == .directory and std.mem.eql(u8, name, "lib") and skip(entry.name)) continue;
                try entries.append(self.alloc, .{
                    .name = try self.alloc.dupe(u8, entry.name),
                    .directory = entry.kind == .directory,
                });
            }
        }
        // Sort siblings independently. Sorting all paths globally gives a
        // different order for entries such as "std" and "std.zig".
        std.mem.sortUnstable(Entry, entries.items, {}, Entry.before);
        for (entries.items) |entry| {
            const child = try std.mem.concat(self.alloc, u8, &.{ name, "/", entry.name });
            const full = try std.mem.concat(self.alloc, u8, &.{ path, "/", entry.name });
            if (entry.directory) {
                try self.tree(h, child, full, contents);
            } else {
                try self.file(h, child, full, contents);
            }
        }
    }

    fn digest(self: Tool, comptime contents: bool) ![64]u8 {
        var h = Hash.init(.{});
        if (!contents) {
            h.update("zig-only-v2\x00");
            h.update(self.exe);
            h.update("\x00");
            h.update(self.lib);
            h.update("\x00");
        }
        try self.file(&h, "zig", self.exe, contents);
        try self.tree(&h, "lib", self.lib, contents);
        return std.fmt.bytesToHex(h.finalResult(), .lower);
    }

    fn fingerprint(self: Tool, cache: Text) ![64]u8 {
        const key = try self.digest(false);
        const path = try std.mem.concat(self.alloc, u8, &.{ cache, "/support/fingerprints/", &key });
        var buf: [65]u8 = undefined;
        const memo = cwd.readFile(self.io, path, &buf) catch "";
        if (memo.len == 64) {
            for (memo) |b| {
                if (!std.ascii.isDigit(b) and (b < 'a' or b > 'f')) break;
            } else return memo[0..64].*;
        }
        const id = try self.digest(true);
        var tmp = try cwd.createFileAtomic(self.io, path, .{
            .make_path = true,
            .replace = true,
            .permissions = .fromMode(0o600),
        });
        defer tmp.deinit(self.io);
        try tmp.file.writeStreamingAll(self.io, &id);
        try tmp.replace(self.io);
        return id;
    }
};

pub fn main(init: std.process.Init) !void {
    const a = init.arena.allocator();
    const args = try init.minimal.args.toSlice(a);
    if (args.len != 5 or !std.mem.eql(u8, args[1], "--sample")) return error.InvalidArguments;
    var buffer: [128 << 10]u8 = undefined;
    const tool: Tool = .{ .io = init.io, .alloc = a, .exe = args[2], .lib = args[3], .buffer = &buffer };
    const start = std.Io.Clock.awake.now(init.io);
    const id = try tool.fingerprint(args[4]);
    const elapsed = start.untilNow(init.io, .awake).toNanoseconds();
    var line: [128]u8 = undefined;
    try std.Io.File.stdout().writeStreamingAll(init.io, try std.fmt.bufPrint(&line, "{d} {s}\n", .{ elapsed, &id }));
}
