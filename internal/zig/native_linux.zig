// This helper only writes two lines. Keep the runtime probe's exact model
// and feature spelling without linking the compiler runtime on first use.
const std = @import("std");
const builtin = @import("builtin");

const report = blk: {
    @setEvalBranchQuota(200000);
    var scratch: [16384]u8 = undefined;
    var buffer = std.heap.FixedBufferAllocator.init(&scratch);
    const query = std.Target.Query.fromTarget(&builtin.target);
    const triple = query.zigTriple(buffer.allocator()) catch @compileError("target exceeds scratch space");
    const cpu = query.serializeCpuAlloc(buffer.allocator()) catch @compileError("CPU exceeds scratch space");
    break :blk triple[0..triple.len].* ++ "\n" ++ cpu[0..cpu.len].* ++ "\n";
};

// Linux enters directly, without a C caller or a return address. Realign
// the stack here. A failed or short write asks Gust to retry the old probe.
pub export fn _start() callconv(.withStackAlign(.c, 1)) noreturn {
    const written = std.os.linux.write(2, report.ptr, report.len);
    std.os.linux.exit(if (written == report.len) 0 else 1);
}
