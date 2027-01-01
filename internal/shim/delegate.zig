// Go selects the route once; aliases rebuild argv/env and exec without extra processes.
const std = @import("std");
const Allocator = std.mem.Allocator;
const Env = std.process.Environ.Map;
const path = std.Io.Dir.path;
const prefix = "GUST_INTERNAL_TRAD_";

const Alias = struct {
    name: []const u8,
    original: ?[]const u8 = null,
    role: enum { c, rust, cosmo, filc, direct } = .c,
};

const aliases = [_]Alias{
    .{ .name = "cc", .original = prefix ++ "TOOL_CC" },
    .{ .name = "c++", .original = prefix ++ "TOOL_CXX" },
    .{ .name = "gcc", .original = prefix ++ "TOOL_GCC" },
    .{ .name = "aarch64-linux-gnu-gcc", .original = prefix ++ "TOOL_AARCH64_LINUX_GNU_GCC" },
    .{ .name = "aarch64-linux-gnu-g++", .original = prefix ++ "TOOL_AARCH64_LINUX_GNU_GXX" },
    .{ .name = "mipsel-linux-gnu-gcc", .original = prefix ++ "TOOL_MIPSEL_LINUX_GNU_GCC" },
    .{ .name = "mipsel-linux-gnu-g++", .original = prefix ++ "TOOL_MIPSEL_LINUX_GNU_GXX" },
    .{ .name = "g++", .original = prefix ++ "TOOL_GXX" },
    .{ .name = "clang", .original = prefix ++ "TOOL_CLANG" },
    .{ .name = "clang++", .original = prefix ++ "TOOL_CLANGXX" },
    .{ .name = "filcc", .original = prefix ++ "TOOL_FILCC" },
    .{ .name = "fil++", .original = prefix ++ "TOOL_FILXX" },
    .{ .name = "cosmocc", .original = prefix ++ "TOOL_COSMOCC", .role = .cosmo },
    .{ .name = "cosmoc++", .original = prefix ++ "TOOL_COSMOCXX", .role = .cosmo },
    .{ .name = "unknown-unknown-cosmo-cc", .original = prefix ++ "TOOL_UNKNOWN_UNKNOWN_COSMO_CC", .role = .cosmo },
    .{ .name = "unknown-unknown-cosmo-c++", .original = prefix ++ "TOOL_UNKNOWN_UNKNOWN_COSMO_CXX", .role = .cosmo },
    .{ .name = "x86_64-unknown-cosmo-cc", .original = prefix ++ "TOOL_X86_64_UNKNOWN_COSMO_CC", .role = .cosmo },
    .{ .name = "x86_64-unknown-cosmo-c++", .original = prefix ++ "TOOL_X86_64_UNKNOWN_COSMO_CXX", .role = .cosmo },
    .{ .name = "aarch64-unknown-cosmo-cc", .original = prefix ++ "TOOL_AARCH64_UNKNOWN_COSMO_CC", .role = .cosmo },
    .{ .name = "aarch64-unknown-cosmo-c++", .original = prefix ++ "TOOL_AARCH64_UNKNOWN_COSMO_CXX", .role = .cosmo },
    .{ .name = "ccache", .original = prefix ++ "TOOL_CCACHE", .role = .direct },
    .{ .name = "sccache", .original = prefix ++ "TOOL_SCCACHE", .role = .direct },
    .{ .name = "distcc", .original = prefix ++ "TOOL_DISTCC", .role = .direct },
    .{ .name = "cmake", .original = prefix ++ "TOOL_CMAKE", .role = .direct },
    .{ .name = "gust-cc" },
    .{ .name = "gust-rustc", .role = .rust },
};

const Command = struct {
    argv: []const []const u8,
    label: ?[]const u8 = null,
    wrapped: bool,
    saved: [4]struct { key: []const u8, value: ?[]const u8 } = undefined,
    saved_count: usize = 0,

    fn set(self: *Command, a: Allocator, env: *Env, key: []const u8, value: []const u8) !void {
        self.saved[self.saved_count] = .{
            .key = key,
            .value = if (env.get(key)) |old| try a.dupe(u8, old) else null,
        };
        self.saved_count += 1;
        try env.put(key, value);
    }

    // Successful exec never returns; retry only a missing automatic wrapper, never a compiler error.
    fn fallback(self: *const Command, env: *Env, err: std.process.ReplaceError) ![]const []const u8 {
        if (!self.wrapped or (err != error.FileNotFound and err != error.NotDir)) return err;
        for (self.saved[0..self.saved_count]) |saved| {
            if (saved.value) |v| {
                try env.put(saved.key, v);
            } else {
                _ = env.swapRemove(saved.key);
            }
        }
        return self.argv[1..];
    }
};

fn cleanPath(a: Allocator, env: *Env, dir: []const u8) !void {
    const old = env.get("PATH") orelse return;
    const buf = try a.alloc(u8, old.len);
    defer a.free(buf);
    var n: usize = 0;
    var first = true;
    var entries = std.mem.splitScalar(u8, old, ':');
    while (entries.next()) |entry| {
        if (std.mem.eql(u8, entry, dir)) continue;
        if (!first) {
            buf[n] = ':';
            n += 1;
        }
        @memcpy(buf[n..][0..entry.len], entry);
        n += entry.len;
        first = false;
    }
    try env.put("PATH", buf[0..n]);
}

fn toolPath(a: Allocator, value: []const u8, dir: []const u8) ![]const u8 {
    if (!path.isAbsolute(value)) return error.ExpectedAbsoluteTool;
    if (std.mem.eql(u8, path.dirname(value) orelse "", dir)) return error.RecursiveTool;
    // swapRemove frees the corresponding environment value before exec.
    return a.dupe(u8, value);
}

fn identify(exe: []const u8) ?Alias {
    const name = path.basename(exe);
    for (aliases) |entry| {
        if (std.mem.eql(u8, name, entry.name)) return entry;
    }
    return null;
}

fn prepare(a: Allocator, env: *Env, args: []const []const u8) !?Command {
    if (args.len == 0) return null;
    var alias = identify(args[0]) orelse return null;
    const dir = env.get(prefix ++ "DIR") orelse "";
    if (dir.len != 0 and !path.isAbsolute(dir)) return error.ExpectedAbsoluteDirectory;
    var tail = args[1..];
    if (alias.original == null) {
        if (tail.len == 0 or tail[0].len == 0) return error.MissingCompiler;
        // CC="gust cc" already routes its compiler.
        if (std.mem.eql(u8, path.basename(tail[0]), "gust")) alias.role = .direct;
        // Preserve project-prepended cache argv, resolving explicit paths to our aliases first.
        if (identify(tail[0])) |first| {
            if (first.original == null) return error.RecursiveTool;
            if (first.role == .direct or first.role == .cosmo) {
                alias.role = first.role;
                if (dir.len != 0 and std.mem.eql(u8, path.dirname(tail[0]) orelse "", dir)) {
                    alias = first;
                    tail = tail[1..];
                }
            }
        }
    }

    if (alias.role == .c and env.contains(prefix ++ "FILC")) {
        const tool = if (alias.original) |key| env.get(key) orelse return error.MissingOriginalTool else tail[0];
        inline for (.{ "/filcc", "/fil++", "/build/bin/clang", "/build/bin/clang++" }) |suffix| {
            if (std.mem.endsWith(u8, tool, suffix)) alias.role = .filc;
        }
    }
    const wrapper = switch (alias.role) {
        .c => env.get(prefix ++ "C"),
        .filc => env.get(prefix ++ "FILC"),
        .rust => env.get(prefix ++ "RUST"),
        .cosmo => env.get(prefix ++ "COSMO"),
        .direct => null,
    } orelse "";
    const wrapped = wrapper.len != 0;
    const skip: usize = @intFromBool(wrapped);
    const leading: usize = @intFromBool(alias.original != null);
    const argv = try a.alloc([]const u8, skip + leading + tail.len);
    if (alias.original) |key| {
        argv[skip] = try toolPath(a, env.get(key) orelse return error.MissingOriginalTool, dir);
    } else if (dir.len != 0 and std.mem.eql(u8, path.dirname(tail[0]) orelse "", dir)) {
        return error.RecursiveTool;
    }
    @memcpy(argv[skip + leading ..], tail);

    var result = Command{ .argv = argv, .wrapped = wrapped };
    if (wrapped) {
        argv[0] = try toolPath(a, wrapper, dir);
        if (alias.role != .cosmo and alias.role != .filc) {
            const trace = if (alias.role == .rust) prefix ++ "RUST_TRACE" else prefix ++ "C_TRACE";
            if (env.get(trace)) |label| {
                if (label.len != 0) result.label = try a.dupe(u8, label);
            }
            if (alias.role == .c) {
                inline for (.{ "CCACHE_PREFIX", "CCACHE_PREFIX_CPP", "CCACHE_REMOTE_STORAGE" }) |key| {
                    // Recipe overrides win; empty value explicitly clears var for local mode.
                    if (env.get(prefix ++ "SET_" ++ key)) |v| {
                        if (v.len == 0 or !env.contains(key)) try result.set(a, env, key, v);
                    }
                }
            }
            const fallback = "SCCACHE_IGNORE_SERVER_IO_ERROR";
            if (env.get(prefix ++ "SET_" ++ fallback)) |v| try result.set(a, env, fallback, v);
        }
    }
    // A compile cannot link. Bypass only Gust's own link launcher so the
    // usual cache, worker or direct compile keeps its single exec.
    if (wrapped and alias.role == .c and std.mem.endsWith(u8, wrapper, "/gust-link-driver")) {
        if (env.get("GUST_INTERNAL_LINK_WRAPPER")) |original| {
            for (tail) |arg| {
                if (!std.mem.eql(u8, arg, "-c")) continue;
                if (original.len == 0) {
                    result.argv = argv[1..];
                    result.wrapped = false;
                    result.label = null;
                } else {
                    argv[0] = try toolPath(a, original, dir);
                    if (result.label != null) result.label = path.basename(argv[0]);
                }
                _ = env.swapRemove("GUST_INTERNAL_LINK_WRAPPER");
                _ = env.swapRemove("GUST_INTERNAL_LINK_TRACE");
                break;
            }
        }
    }
    if (dir.len != 0) try cleanPath(a, env, dir);
    // A package build configures CMake with Gust's launcher, so its build
    // step still needs the route.
    const nested = alias.role == .direct and std.mem.eql(u8, alias.name, "cmake") and env.contains(prefix ++ "CMAKE");
    var i: usize = env.keys().len;
    while (i != 0) {
        i -= 1;
        const key = env.keys()[i];
        if (!std.mem.startsWith(u8, key, prefix)) continue;
        const name = key[prefix.len..];
        if (nested and (std.mem.eql(u8, name, "C") or std.mem.eql(u8, name, "C_TRACE") or std.mem.startsWith(u8, name, "SET_"))) continue;
        _ = env.swapRemove(key);
    }
    return result;
}

fn replace(io: std.Io, env: *const Env, argv: []const []const u8) std.process.ReplaceError {
    if (std.mem.findScalar(u8, argv[0], '/') != null)
        return std.process.replace(io, .{ .argv = argv, .environ_map = env });
    // std.process.replace searches parent PATH; search cleaned PATH explicitly while keeping argv[0].
    var entries = std.mem.splitScalar(u8, env.get("PATH") orelse std.Io.Threaded.default_PATH, ':');
    var buf: [std.Io.Dir.max_path_bytes]u8 = undefined;
    var failure: std.process.ReplaceError = error.FileNotFound;
    while (entries.next()) |entry| {
        const candidate = std.fmt.bufPrint(&buf, "{s}/{s}", .{ if (entry.len == 0) "." else entry, argv[0] }) catch continue;
        switch (std.process.replace(io, .{
            .exe = .{ .explicit = .{ .dir = .cwd(), .path = candidate } },
            .argv = argv,
            .environ_map = env,
        })) {
            error.FileNotFound, error.NotDir => continue,
            error.AccessDenied, error.PermissionDenied, error.IsDir => failure = error.AccessDenied,
            else => |err| return err,
        }
    }
    return failure;
}

pub fn dispatch(init: std.process.Init, args: []const []const u8) !void {
    const cmd = try prepare(init.arena.allocator(), init.environ_map, args) orelse return;
    if (cmd.label) |label| std.debug.print("gust: {s:<8} {s} [Zig shim]\n", .{ path.basename(args[0]), label });
    const err = replace(init.io, init.environ_map, cmd.argv);
    const bare = try cmd.fallback(init.environ_map, err);
    if (cmd.label != null) std.debug.print("gust: {s:<8} wrapper missing, using compiler [Zig shim]\n", .{path.basename(args[0])});
    return replace(init.io, init.environ_map, bare);
}

const testing = std.testing;

test "compile-only bypasses Gust link dispatch without changing the compiler route" {
    for ([_][]const u8{ "", "/helpers/ccache" }) |original| {
        for ([_]bool{ true, false }) |compile| {
            var arena = std.heap.ArenaAllocator.init(testing.allocator);
            defer arena.deinit();
            var env = Env.init(arena.allocator());
            try seed(&env);
            try env.put(prefix ++ "TOOL_CC", "/real/cc");
            try env.put(prefix ++ "C", "/helpers/gust-link-driver");
            try env.put("GUST_INTERNAL_LINK_WRAPPER", original);
            try env.put("GUST_INTERNAL_LINK_TRACE", "json");
            const args: []const []const u8 = if (compile) &.{ "cc", "-c", "name with spaces.c" } else &.{ "cc", "one.o", "-o", "app" };
            const cmd = (try prepare(arena.allocator(), &env, args)).?;
            if (!compile) {
                try expectArgs(&.{ "/helpers/gust-link-driver", "/real/cc", "one.o", "-o", "app" }, cmd.argv);
            } else if (original.len == 0) {
                try expectArgs(&.{ "/real/cc", "-c", "name with spaces.c" }, cmd.argv);
                try testing.expect(!cmd.wrapped);
            } else {
                try expectArgs(&.{ original, "/real/cc", "-c", "name with spaces.c" }, cmd.argv);
                try testing.expectEqualStrings("ccache", cmd.label.?);
            }
            try testing.expectEqual(!compile, env.contains("GUST_INTERNAL_LINK_WRAPPER"));
            try testing.expectEqual(!compile, env.contains("GUST_INTERNAL_LINK_TRACE"));
        }
    }
}

fn expectArgs(want: []const []const u8, actual: []const []const u8) !void {
    try testing.expectEqual(want.len, actual.len);
    for (want, actual) |expected, received| try testing.expectEqualStrings(expected, received);
}

fn seed(env: *Env) !void {
    try env.put("PATH", ":/shim:/real::/shim:/shim-suffix:");
    try env.put("MAKEFLAGS", "-j4 --jobserver-auth=3,4");
    try env.put("CCACHE_PREFIX", "original");
    try env.put("SCCACHE_IGNORE_SERVER_IO_ERROR", "0");
    try env.put(prefix ++ "DIR", "/shim");
    try env.put(prefix ++ "C", "/helpers/c wrapper");
    try env.put(prefix ++ "RUST", "/helpers/rust wrapper");
    try env.put(prefix ++ "C_TRACE", "ccache + distcc on misses");
    try env.put(prefix ++ "RUST_TRACE", "sccache");
    try env.put(prefix ++ "SET_CCACHE_PREFIX", "");
    try env.put(prefix ++ "SET_CCACHE_PREFIX_CPP", "custom preprocessor");
    try env.put(prefix ++ "SET_CCACHE_REMOTE_STORAGE", "");
    try env.put(prefix ++ "SET_SCCACHE_IGNORE_SERVER_IO_ERROR", "1");
    try env.put(prefix ++ "UNKNOWN", "private");
}

fn expectClean(env: *const Env) !void {
    for (env.keys()) |key| try testing.expect(!std.mem.startsWith(u8, key, prefix));
    try testing.expectEqualStrings(":/real::/shim-suffix:", env.get("PATH").?);
    try testing.expectEqualStrings("-j4 --jobserver-auth=3,4", env.get("MAKEFLAGS").?);
}

fn expectSettings(env: *const Env, c: bool, sccache: bool) !void {
    try testing.expectEqualStrings(if (c) "" else "original", env.get("CCACHE_PREFIX").?);
    if (c) {
        try testing.expectEqualStrings("custom preprocessor", env.get("CCACHE_PREFIX_CPP").?);
        try testing.expectEqualStrings("", env.get("CCACHE_REMOTE_STORAGE").?);
    } else {
        try testing.expect(!env.contains("CCACHE_PREFIX_CPP"));
        try testing.expect(!env.contains("CCACHE_REMOTE_STORAGE"));
    }
    try testing.expectEqualStrings(if (sccache) "1" else "0", env.get("SCCACHE_IGNORE_SERVER_IO_ERROR").?);
}

test "Zig and unrelated basenames keep the compiler protocol and environment" {
    var env = Env.init(testing.allocator);
    defer env.deinit();
    try seed(&env);
    try env.put("GUST_INTERNAL_ZIG", "/bin/zig");
    for ([_][]const u8{ "/shim/zig", "zig-shim", "other", "/bin/cc-other", "gust", "rustc" }) |name| {
        const result = try prepare(testing.allocator, &env, &.{ name, "build-obj", "--listen=-" });
        try testing.expect(result == null);
    }
    try testing.expectEqualStrings("/bin/zig", env.get("GUST_INTERNAL_ZIG").?);
    try testing.expectEqualStrings(":/shim:/real::/shim:/shim-suffix:", env.get("PATH").?);
    try testing.expect(env.contains(prefix ++ "C_TRACE"));
    try expectSettings(&env, false, false);
}

test "all compiler aliases forward the original tool and exact arguments" {
    inline for (.{
        .{ "cc", "CC" },
        .{ "c++", "CXX" },
        .{ "gcc", "GCC" },
        .{ "aarch64-linux-gnu-gcc", "AARCH64_LINUX_GNU_GCC" },
        .{ "aarch64-linux-gnu-g++", "AARCH64_LINUX_GNU_GXX" },
        .{ "mipsel-linux-gnu-gcc", "MIPSEL_LINUX_GNU_GCC" },
        .{ "mipsel-linux-gnu-g++", "MIPSEL_LINUX_GNU_GXX" },
        .{ "g++", "GXX" },
        .{ "clang", "CLANG" },
        .{ "clang++", "CLANGXX" },
        .{ "filcc", "FILCC" },
        .{ "fil++", "FILXX" },
    }) |pair| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        const tool = "/real path/" ++ pair[0];
        try env.put(prefix ++ "TOOL_" ++ pair[1], tool);
        const args = &.{ "/shim/" ++ pair[0], "-c", "name with spaces.c", "", "-DQUOTE='x'", "a\nb" };
        const plan = (try prepare(arena.allocator(), &env, args)).?;
        try expectArgs(&.{ "/helpers/c wrapper", tool, "-c", "name with spaces.c", "", "-DQUOTE='x'", "a\nb" }, plan.argv);
        try testing.expectEqualStrings("ccache + distcc on misses", plan.label.?);
        try expectSettings(&env, true, true);
        try expectClean(&env);
    }
}

test "Fil-C on a local route bypasses automatic cache settings" {
    inline for (.{ "/tools/build/bin/clang", "/tools/build/bin/clang++", "/tools/filcc", "/tools/fil++" }) |tool| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        try env.put(prefix ++ "FILC", "/helpers/filc");
        const plan = (try prepare(arena.allocator(), &env, &.{ "gust-cc", tool, "-c", "a b.c" })).?;
        try expectArgs(&.{ "/helpers/filc", tool, "-c", "a b.c" }, plan.argv);
        try expectSettings(&env, false, false);
        try expectClean(&env);
    }
}

test "explicit cache tools never receive automatic wrappers, labels or settings" {
    inline for (.{ .{ "ccache", "CCACHE" }, .{ "sccache", "SCCACHE" }, .{ "distcc", "DISTCC" } }) |pair| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        const original = "/real/" ++ pair[0];
        try env.put(prefix ++ "TOOL_" ++ pair[1], original);
        const plan = (try prepare(arena.allocator(), &env, &.{ pair[0], "cc", "-c", "input file.c" })).?;
        try expectArgs(&.{ original, "cc", "-c", "input file.c" }, plan.argv);
        try testing.expect(plan.label == null);
        try expectSettings(&env, false, false);
        try expectClean(&env);
    }
}

test "C and Rust launchers keep argv including the project compiler choice" {
    for ([_]bool{ false, true }) |rust| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        const launcher: []const u8 = if (rust) "gust-rustc" else "gust-cc";
        const wrapper: []const u8 = if (rust) "/helpers/rust wrapper" else "/helpers/c wrapper";
        const label: []const u8 = if (rust) "sccache" else "ccache + distcc on misses";
        const plan = (try prepare(arena.allocator(), &env, &.{ launcher, "/project toolchain/compiler", "", "a b", "--" })).?;
        try expectArgs(&.{ wrapper, "/project toolchain/compiler", "", "a b", "--" }, plan.argv);
        try testing.expectEqualStrings(label, plan.label.?);
        try expectSettings(&env, !rust, true);
        try expectClean(&env);
    }
}

test "empty and missing wrapper settings pass through unchanged" {
    for ([_][]const u8{ "cc", "gust-cc", "gust-rustc" }) |name| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        try env.put(prefix ++ "TOOL_CC", "/real/cc");
        try env.put(prefix ++ "C", "");
        _ = env.swapRemove(prefix ++ "RUST");
        const alias = std.mem.eql(u8, name, "cc");
        const args: []const []const u8 = if (alias) &.{ name, "-v" } else &.{ name, "compiler", "-v" };
        const plan = (try prepare(arena.allocator(), &env, args)).?;
        try expectArgs(&.{ if (alias) "/real/cc" else "compiler", "-v" }, plan.argv);
        try testing.expect(plan.label == null);
        try expectSettings(&env, false, false);
        try expectClean(&env);
    }
}

test "remove only complete private directory entries and preserve all empty components" {
    var env = Env.init(testing.allocator);
    defer env.deinit();
    try cleanPath(testing.allocator, &env, "/shim");
    try testing.expect(!env.contains("PATH"));
    for ([_][2][]const u8{
        .{ "/shim:/shim:/bin:/shim", "/bin" },
        .{ "/shim:/shim", "" },
        .{ "::/shim::", ":::" },
        .{ "", "" },
        .{ "/shim/:/shim2:/x/shim", "/shim/:/shim2:/x/shim" },
        .{ "/a::/shim:/b:", "/a::/b:" },
    }) |pair| {
        try env.put("PATH", pair[0]);
        try cleanPath(testing.allocator, &env, "/shim");
        try testing.expectEqualStrings(pair[1], env.get("PATH").?);
    }
}

test "reject incomplete and recursively configured delegates" {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    const a = arena.allocator();
    var env = Env.init(testing.allocator);
    defer env.deinit();
    try seed(&env);
    try testing.expectError(error.MissingCompiler, prepare(a, &env, &.{"gust-cc"}));
    try testing.expectError(error.MissingCompiler, prepare(a, &env, &.{ "gust-rustc", "" }));
    try testing.expectError(error.MissingOriginalTool, prepare(a, &env, &.{"cc"}));
    try env.put(prefix ++ "TOOL_CC", "cc");
    try testing.expectError(error.ExpectedAbsoluteTool, prepare(a, &env, &.{"cc"}));
    try env.put(prefix ++ "TOOL_CC", "/shim/cc");
    try testing.expectError(error.RecursiveTool, prepare(a, &env, &.{"cc"}));
    try env.put(prefix ++ "TOOL_CC", "/real/cc");
    try env.put(prefix ++ "C", "/shim/ccache");
    try testing.expectError(error.RecursiveTool, prepare(a, &env, &.{"cc"}));
    try testing.expectError(error.RecursiveTool, prepare(a, &env, &.{ "gust-cc", "/shim/gcc" }));
}

test "explicit launchers in front of a compiler are not wrapped twice" {
    for ([_][]const u8{ "gust-cc", "gust-rustc" }) |launcher| {
        for ([_][]const u8{ "ccache", "/custom/distcc", "/custom/sccache", "/shim/sccache" }) |first| {
            var arena = std.heap.ArenaAllocator.init(testing.allocator);
            defer arena.deinit();
            var env = Env.init(testing.allocator);
            defer env.deinit();
            try seed(&env);
            try env.put(prefix ++ "TOOL_SCCACHE", "/real/sccache");
            const plan = (try prepare(arena.allocator(), &env, &.{ launcher, first, "my compiler", "", "--flag" })).?;
            const want = if (std.mem.eql(u8, first, "/shim/sccache")) "/real/sccache" else first;
            try expectArgs(&.{ want, "my compiler", "", "--flag" }, plan.argv);
            try testing.expect(plan.label == null);
            try expectClean(&env);
            try expectSettings(&env, false, false);
        }
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        try testing.expectError(error.RecursiveTool, prepare(testing.allocator, &env, &.{ launcher, launcher, "other" }));
        try testing.expectError(error.RecursiveTool, prepare(testing.allocator, &env, &.{ launcher, "/other/gust-cc", "other" }));
    }
}

test "automatic ccache prefix respects recipe settings, local mode clears them" {
    const Case = struct { original: ?[]const u8, setting: []const u8, expected: []const u8 };
    for ([_]Case{
        .{ .original = null, .setting = "distcc", .expected = "distcc" },
        .{ .original = "", .setting = "distcc", .expected = "" },
        .{ .original = "custom", .setting = "distcc", .expected = "custom" },
        .{ .original = "custom", .setting = "", .expected = "" },
    }) |case| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try env.put(prefix ++ "C", "/tools/ccache");
        try env.put(prefix ++ "SET_CCACHE_PREFIX", case.setting);
        if (case.original) |value| try env.put("CCACHE_PREFIX", value);
        const plan = (try prepare(arena.allocator(), &env, &.{ "gust-cc", "gcc", "-c" })).?;
        try testing.expectEqualStrings(case.expected, env.get("CCACHE_PREFIX").?);
        try testing.expect(plan.label == null);
    }
}

test "a launcher leaves gust as a compiler to route itself" {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    const a = arena.allocator();
    for ([_][]const u8{ "gust", "/opt/gust" }) |gust| {
        var env = Env.init(a);
        try seed(&env);
        const cmd = (try prepare(a, &env, &.{ "/cache/gust-cc", gust, "cc", "-c", "a.c" })).?;
        try expectArgs(&.{ gust, "cc", "-c", "a.c" }, cmd.argv);
        try testing.expect(!cmd.wrapped);
        try expectClean(&env);
    }
}

test "cmake called from a build sees only real compiler directories" {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    var env = Env.init(testing.allocator);
    defer env.deinit();
    try seed(&env);
    try env.put(prefix ++ "TOOL_CMAKE", "/real tools/cmake");
    try env.put("CMAKE_C_COMPILER_LAUNCHER", "/custom");
    const cmd = (try prepare(arena.allocator(), &env, &.{ "/shim/cmake", "-S", ".", "-B", "space dir" })).?;
    try expectArgs(&.{ "/real tools/cmake", "-S", ".", "-B", "space dir" }, cmd.argv);
    try expectClean(&env);
    try expectSettings(&env, false, false);
    try testing.expectEqualStrings("/custom", env.get("CMAKE_C_COMPILER_LAUNCHER").?);
    try testing.expect(cmd.label == null);
    try testing.expectError(error.FileNotFound, cmd.fallback(&env, error.FileNotFound));
}

test "cmake in a package build keeps the compiler route" {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    var env = Env.init(testing.allocator);
    defer env.deinit();
    try seed(&env);
    try env.put(prefix ++ "TOOL_CMAKE", "/real/cmake");
    try env.put(prefix ++ "CMAKE", "1");
    _ = (try prepare(arena.allocator(), &env, &.{ "cmake", "--build", "." })).?;
    try testing.expectEqualStrings(":/real::/shim-suffix:", env.get("PATH").?);
    try testing.expect(!env.contains(prefix ++ "DIR") and !env.contains(prefix ++ "TOOL_CMAKE"));
    const cc = (try prepare(arena.allocator(), &env, &.{ "gust-cc", "/usr/bin/cc", "-c" })).?;
    try expectArgs(&.{ "/helpers/c wrapper", "/usr/bin/cc", "-c" }, cc.argv);
    try expectClean(&env);
}

test "a missing automatic wrapper restores the caller environment and exact argv" {
    for ([_][]const u8{ "gust-rustc", "gust-cc", "cc" }) |name| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        try env.put(prefix ++ "TOOL_CC", "/tools/cc");
        const is_cc = std.mem.eql(u8, name, "cc");
        const args: []const []const u8 = if (is_cc) &.{ name, "", "two words" } else &.{ name, "/tools/cc", "", "two words" };
        const cmd = (try prepare(arena.allocator(), &env, args)).?;
        try testing.expectError(error.AccessDenied, cmd.fallback(&env, error.AccessDenied));
        try testing.expectError(error.InvalidExe, cmd.fallback(&env, error.InvalidExe));
        try expectSettings(&env, !std.mem.eql(u8, name, "gust-rustc"), true);
        try expectArgs(&.{ "/tools/cc", "", "two words" }, try cmd.fallback(&env, if (is_cc) error.NotDir else error.FileNotFound));
        try expectClean(&env);
        try expectSettings(&env, false, false);
    }
}

test "missing explicit launchers preserve the failure" {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    var env = Env.init(testing.allocator);
    defer env.deinit();
    try seed(&env);
    const cmd = (try prepare(arena.allocator(), &env, &.{ "gust-cc", "/elsewhere/ccache", "/real/cc", "-c" })).?;
    try testing.expectError(error.FileNotFound, cmd.fallback(&env, error.FileNotFound));
    try expectSettings(&env, false, false);
}

test "cosmopolitan aliases and gust-cc route to COSMO without ccache settings" {
    inline for (.{
        .{ "cosmocc", "COSMOCC" },
        .{ "cosmoc++", "COSMOCXX" },
        .{ "unknown-unknown-cosmo-cc", "UNKNOWN_UNKNOWN_COSMO_CC" },
        .{ "unknown-unknown-cosmo-c++", "UNKNOWN_UNKNOWN_COSMO_CXX" },
        .{ "x86_64-unknown-cosmo-cc", "X86_64_UNKNOWN_COSMO_CC" },
        .{ "x86_64-unknown-cosmo-c++", "X86_64_UNKNOWN_COSMO_CXX" },
        .{ "aarch64-unknown-cosmo-cc", "AARCH64_UNKNOWN_COSMO_CC" },
        .{ "aarch64-unknown-cosmo-c++", "AARCH64_UNKNOWN_COSMO_CXX" },
    }) |pair| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        const tool = "/cosmo/bin/" ++ pair[0];
        try env.put(prefix ++ "TOOL_" ++ pair[1], tool);
        try env.put(prefix ++ "COSMO", "/tmp/gust-cosmo");
        const plan = (try prepare(arena.allocator(), &env, &.{ "/shim/" ++ pair[0], "-c", "main.c", "-o", "main.o" })).?;
        try expectArgs(&.{ "/tmp/gust-cosmo", tool, "-c", "main.c", "-o", "main.o" }, plan.argv);
        try testing.expect(plan.label == null);
        try expectSettings(&env, false, false);
        try expectClean(&env);
    }

    // CMake gust-cc with cosmocc routes to COSMO, never ccache, and passes
    // through directly when COSMO is unset (outside Gust).
    for ([_]bool{ true, false }) |active| {
        var arena = std.heap.ArenaAllocator.init(testing.allocator);
        defer arena.deinit();
        var env = Env.init(testing.allocator);
        defer env.deinit();
        try seed(&env);
        if (active) try env.put(prefix ++ "COSMO", "/tmp/gust-cosmo");
        const plan = (try prepare(arena.allocator(), &env, &.{ "gust-cc", "/cosmo/bin/cosmocc", "-c", "a.c" })).?;
        if (active) {
            try expectArgs(&.{ "/tmp/gust-cosmo", "/cosmo/bin/cosmocc", "-c", "a.c" }, plan.argv);
        } else {
            try expectArgs(&.{ "/cosmo/bin/cosmocc", "-c", "a.c" }, plan.argv);
        }
        try testing.expect(plan.label == null);
        try expectSettings(&env, false, false);
        try expectClean(&env);
    }
}
