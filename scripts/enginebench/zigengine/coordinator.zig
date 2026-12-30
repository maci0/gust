const std = @import("std");
const Io = std.Io;
const Allocator = std.mem.Allocator;
const wire = @import("wire.zig");
const cache = @import("cache.zig");
const worker = @import("worker.zig");

pub const Options = struct {
    socket: []const u8,
    project: []const u8,
    client_cache: []const u8,
    worker_exe: []const u8,
    worker_cache: []const u8,
    slots: usize,
    jobs: usize,
};

const Counters = struct {
    client_hits: usize = 0,
    worker_hits: usize = 0,
    compilations: usize = 0,
    object_bytes: u64 = 0,

    fn add(total: *Counters, c: Counters) void {
        total.client_hits += c.client_hits;
        total.worker_hits += c.worker_hits;
        total.compilations += c.compilations;
        total.object_bytes += c.object_bytes;
    }
};

const State = struct {
    io: Io,
    gpa: Allocator,
    options: Options,
    server: Io.net.Server,
    project: Io.Dir,
    client: Io.Dir,
    next: std.atomic.Value(usize) = .init(0),
    done: Io.Queue(?anyerror),
};

const Slot = struct {
    child: std.process.Child,
    stats: Counters = .{},

    fn start(io: Io, options: Options, index: usize) !Slot {
        var buf: [32]u8 = undefined;
        const slot = try std.fmt.bufPrint(&buf, "{d}", .{index});
        return .{ .child = try std.process.spawn(io, .{
            .argv = &.{ options.worker_exe, "worker", options.worker_cache, slot },
            .stdin = .pipe,
            .stdout = .pipe,
        }) };
    }

    fn finishAfterError(slot: *Slot, io: Io) void {
        if (slot.child.id == null) return;
        if (slot.child.stdin != null) worker.closeInput(io, &slot.child);
        // A failed shim may interrupt a response larger than the pipe's
        // capacity. Closing our read end lets the worker finish and exit.
        if (slot.child.stdout) |out| {
            out.close(io);
            slot.child.stdout = null;
        }
        _ = slot.child.wait(io) catch {
            slot.child.kill(io);
            return;
        };
    }

    fn task(slot: *Slot, state: *State) void {
        const err: ?anyerror = if (slot.serve(state)) null else |err| err;
        state.done.putOneUncancelable(state.io, err) catch unreachable;
    }

    fn serve(slot: *Slot, state: *State) !void {
        var arena = std.heap.ArenaAllocator.init(state.gpa);
        defer arena.deinit();
        var rbuf: [8192]u8 = undefined;
        var wbuf: [8192]u8 = undefined;
        var input = slot.child.stdout.?.readerStreaming(state.io, &rbuf);
        var output = slot.child.stdin.?.writerStreaming(state.io, &wbuf);
        // Each task accepts its next connection only after the previous shim
        // has acknowledged the reply. No per-job threads or process launches.
        while (state.next.fetchAdd(1, .monotonic) < state.options.jobs) {
            const client = try state.server.accept(state.io);
            defer client.close(state.io);
            defer _ = arena.reset(.retain_capacity);
            try slot.handle(arena.allocator(), state, client, &input.interface, &output.interface);
        }
    }

    fn handle(slot: *Slot, alloc: Allocator, state: *State, client: Io.net.Stream, in: *Io.Reader, out: *Io.Writer) !void {
        var rbuf: [4096]u8 = undefined;
        var wbuf: [4096]u8 = undefined;
        var reader = client.reader(state.io, &rbuf);
        var writer = client.writer(state.io, &wbuf);
        const req = try wire.readFrame(&reader.interface, alloc, wire.max_request) orelse return error.MissingRequest;
        const name = try wire.sourceName(req, state.options.project);
        const source = try cache.readFile(alloc, state.io, state.project, name, wire.max_source);
        const key = wire.hash(source);
        const result = if (try cache.lookup(alloc, state.io, state.client, key)) |record| blk: {
            slot.stats.client_hits += 1;
            break :blk record;
        } else blk: {
            try wire.writeFrame(out, &key, source);
            const response = try wire.readFrame(in, alloc, wire.max_response) orelse return error.MissingWorkerResponse;
            if (response.len <= 1 or response[0] > 1) return error.InvalidWorkerResponse;
            const record = try wire.Record.decode(response[1..]);
            try cache.save(state.io, state.client, key, record);
            if (response[0] == 1) slot.stats.worker_hits += 1 else slot.stats.compilations += 1;
            break :blk record;
        };
        slot.stats.object_bytes += result.object.len;
        try wire.writeFrame(&writer.interface, "", result.reply);
        if (try reader.interface.takeByte() != 1) return error.MissingAck;
    }
};

pub fn run(alloc: Allocator, io: Io, options: Options) !void {
    if (options.slots == 0 or options.jobs > std.math.maxInt(usize) - options.slots) return error.InvalidCounts;
    const project = try Io.Dir.openDirAbsolute(io, options.project, .{});
    defer project.close(io);
    const client = try Io.Dir.openDirAbsolute(io, options.client_cache, .{});
    defer client.close(io);
    const slots = try alloc.alloc(Slot, options.slots);
    defer alloc.free(slots);
    const results = try alloc.alloc(?anyerror, options.slots);
    defer alloc.free(results);
    const address = try Io.net.UnixAddress.init(options.socket);
    var state: State = .{
        .io = io,
        .gpa = alloc,
        .options = options,
        .project = project,
        .client = client,
        .server = try address.listen(io, .{}),
        .done = .init(results),
    };
    defer Io.Dir.cwd().deleteFile(io, options.socket) catch {};
    defer state.server.deinit(io);
    var started: usize = 0;
    errdefer for (slots[0..started]) |*slot| slot.finishAfterError(io);
    for (slots, 0..) |*slot, index| {
        slot.* = try Slot.start(io, options, index);
        started += 1;
    }
    var group: Io.Group = .init;
    defer group.cancel(io);
    for (slots) |*slot| try group.concurrent(io, Slot.task, .{ slot, &state });
    try Io.File.stdout().writeStreamingAll(io, "READY\n");
    // The first failed slot cancels peers, including those blocked in accept.
    for (slots) |_| if (try state.done.getOne(io)) |err| return err;
    try group.await(io);
    for (slots) |*slot| worker.closeInput(io, &slot.child);
    var total: Counters = .{};
    for (slots) |*slot| {
        if (!(try slot.child.wait(io)).success()) return error.WorkerExited;
        total.add(slot.stats);
    }
    var buffer: [128]u8 = undefined;
    const summary = try std.fmt.bufPrint(&buffer, "{d} {d} {d} {d}\n", .{
        total.client_hits, total.worker_hits, total.compilations, total.object_bytes,
    });
    try Io.File.stdout().writeStreamingAll(io, summary);
}
