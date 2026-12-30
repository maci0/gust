const std = @import("std");

const socket_env = "GUST_INTERNAL_SOCKET";
const real_env = "GUST_INTERNAL_ZIG";

fn compile(init: std.process.Init, args: []const []const u8) ![]const u8 {
    const allocator = init.arena.allocator();
    const io = init.io;
    if (args.len < 2 or !std.mem.eql(u8, args[args.len - 1], "--listen=-")) return error.Pass;
    var eligible = false;
    for ([_][]const u8{ "build-exe", "build-lib", "build-obj", "test", "test-obj" }) |name| {
        if (std.mem.eql(u8, args[0], name)) eligible = true;
    }
    if (!eligible) return error.Pass;
    for (args) |arg| if (std.mem.eql(u8, arg, "configurer")) return error.Pass;
    const socket = try std.Io.net.UnixAddress.init(init.environ_map.get(socket_env) orelse return error.Pass);
    const stream = try socket.connect(io);
    defer stream.close(io);
    const req = try std.json.Stringify.valueAlloc(allocator, .{
        .Dir = try std.process.currentPathAlloc(io, allocator),
        .Args = args,
    }, .{});
    var wbuf: [4096]u8 = undefined;
    var writer = stream.writer(io, &wbuf);
    try writer.interface.writeAll(req);
    try writer.interface.writeByte('\n');
    try writer.interface.flush();
    var rbuf: [8192]u8 = undefined;
    var reader = stream.reader(io, &rbuf);
    const b = try reader.interface.allocRemaining(allocator, .limited(32 << 20));
    if (b.len < 4 or b[0] != '"' or b[b.len - 2] != '"' or b[b.len - 1] != '\n') return error.Pass;
    const encoded = b[1 .. b.len - 2];
    const decoder = std.base64.standard.Decoder;
    const result = try allocator.alloc(u8, try decoder.calcSizeForSlice(encoded));
    try decoder.decode(result, encoded);
    return result;
}

pub fn main(init: std.process.Init) !void {
    const a = init.arena.allocator();
    const args = try init.minimal.args.toSlice(a);
    const reply = compile(init, args[1..]) catch {
        const argv = try a.alloc([]const u8, args.len);
        argv[0] = try a.dupe(u8, init.environ_map.get(real_env) orelse return error.MissingCompiler);
        for (args[1..], 1..) |arg, i| argv[i] = arg;
        _ = init.environ_map.swapRemove(real_env);
        _ = init.environ_map.swapRemove(socket_env);
        return std.process.replace(init.io, .{ .argv = argv, .environ_map = init.environ_map });
    };
    var input: [16]u8 = undefined;
    var reader = std.Io.File.stdin().readerStreaming(init.io, &.{});
    try reader.interface.readSliceAll(&input);
    var update_exit: [16]u8 = @splat(0);
    update_exit[0] = 1;
    if (!std.mem.eql(u8, &input, &update_exit)) return error.InvalidRequest;
    try std.Io.File.stdout().writeStreamingAll(init.io, reply);
}
