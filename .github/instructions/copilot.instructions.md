# Maintaining iofd

See [descriptor ownership](../../agents/close.md) for the caller contract and [examples](../../example_linux_test.go) for observable results.

## Review

Report only confirmed P1 or P2 defects. Give the file and line, reachable failure, supporting code or contract and smallest correction. Omit speculative hardening, style suggestions and general summaries.

- Trace the original descriptor, duplicates and borrowed numbers through success, error and shutdown. Atomic loads and the swap to `-1` protect one `FD` variable. Check for use after close, including queued work and descriptor reuse, under the documented caller contract.
- Check buffer bounds, pointer lifetimes and cleanup on every exit. Look for conflicting access to mappings and to the signal mask during `SetMask`.
- Verify syscall numbers, flags, argument layouts, return counts and error translation against the target ABI. Preserve the direct `zcall` path. Linux `getpid` and `gettid` succeed under normal conditions. Check fallible calls such as `tgkill`.
- Keep fixed-size success paths on `EventFD`, `TimerFD` and `SignalFD` allocation-free. Support allocation findings with measurements or a concrete escape. Check assembly pointer lifetimes and layout assertions before flagging unsafe code.
- Check build tags and public contracts against the implementation and the [platform table](../../README.md#platform-support). Linux riscv64 and loong64 are compile-only CI targets.

On `iox.ErrWouldBlock`, check how callers preserve pending work until the descriptor is ready. Flag `unsafe.Slice`, `//go:nosplit`, `noCopy` or compile-time layout checks only when the code violates the caller contract or target ABI.

On Linux, run `go vet ./...`, `go test -timeout=120s ./...` and `go test -timeout=120s -race ./...`. See [benchmarks](../../README.md#benchmarks) for focused workloads.
