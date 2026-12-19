# iofd

[![Go Reference](https://pkg.go.dev/badge/code.hybscloud.com/iofd.svg)](https://pkg.go.dev/code.hybscloud.com/iofd)
[![Benchmarks](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml/badge.svg)](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml)
[![Codecov](https://codecov.io/gh/hayabusa-cloud/iofd/graph/badge.svg)](https://codecov.io/gh/hayabusa-cloud/iofd)
[![License: MIT](https://img.shields.io/badge/License-MIT.svg)](LICENSE)

File descriptors for Go on Linux, Darwin, and FreeBSD.

**English** | [简体中文](README.zh-CN.md) | [Español](README.es.md) | [日本語](README.ja.md) | [Français](README.fr.md)

## Overview

`iofd` is a Go package for managing Unix file descriptors and their lifetimes. A file descriptor is a number that identifies an open file, socket, or other resource within a process.

Consider an event loop that watches a socket for incoming data. As long as the owner keeps the descriptor open, the loop can borrow its number through `Fd()`, the only method of `PollFd`. If the loop needs to keep watching after the original closes, pass it a duplicate created with `FD.Dup`. The duplicate refers to the same socket, and the loop can close it independently.

The core `FD` type supports reads, writes, and flag changes. On Linux, `iofd` also provides handles for event counters, timers, processes, memory-backed files, and signals. All of these handles share the `Fd` and `Close` methods.

## Installation

Use Go 1.27 or later.

```sh
go get code.hybscloud.com/iofd
```

Run the [examples](example_linux_test.go) on Linux with `go test -timeout=120s -run '^Example' -v .` from the module root.

## FD operations

`NewFD` wraps an existing descriptor number. Copying an open `FD` copies that number. If one copy closes it and the kernel reuses the number, closing the other copy can close an unrelated file. Pass a `*iofd.FD` to share the same handle or call `Dup` to create a [second descriptor](https://man7.org/linux/man-pages/man2/dup.2.html).

This function takes ownership of `rawFd`, a descriptor for a temporary file opened for reading and writing (`O_RDWR`). The file contains `ab`, and the next read starts at byte 0.

```go
fd := iofd.NewFD(rawFd)
defer fd.Close()

dup, err := fd.Dup() // Separate descriptors, shared file offset.
if err != nil {
	return 0, err
}
defer dup.Close()

var buf [1]byte
n, err := fd.Read(buf[:]) // Reads 'a' and advances the shared offset to 1.
if err != nil {
	return 0, err
}
return dup.Write(buf[:n]) // Overwrites 'b', leaving "aa".
```

The kernel stores the current file position, or offset, in an open file description that `fd` and `dup` share. Reading `a` through `fd` advances that offset to the second byte. The write through `dup` therefore replaces `b` with `a`, returns `(1, nil)`, and leaves `aa` in the file.

If you borrow `rawFd`, omit `defer fd.Close()`. Keep the original open through `Dup` and any other use of `fd`. Close only `dup`. See [who closes the descriptor](agents/close.md).

| Operation | Effect |
|-----------|------|
| `fd.Raw()` | Returns the borrowed descriptor number (`int32`). Keep `fd` open while using it. |
| `fd.Valid()` | Reports whether the stored descriptor number is nonnegative. Another goroutine can close `fd` immediately afterward. |
| `fd.SetNonblock(true)` | Sets the nonblocking flag (`O_NONBLOCK`) for `fd` and its duplicates. |
| `fd.SetCloexec(true)` | Sets the close-on-exec flag (`FD_CLOEXEC`) on `fd` alone. `Dup` sets it on the new descriptor automatically. |

`Fd()` returns the borrowed number as an `int`. Before `Close`, stop new work and wait for every operation and borrower to finish. `Close` atomically replaces the number with `-1`. Repeated calls on the same variable return `nil`.

### I/O results

`FD.Read` and `FD.Write` make at most one system call through [`zcall`](https://pkg.go.dev/code.hybscloud.com/zcall). These calls bypass Go’s syscall scheduling hooks, so a blocking call can delay other goroutines.

- A short stream write can succeed with `n < len(p)`. Continue with `p[n:]`.
- A failed system call returns zero bytes and an error. For `EAGAIN`, `iofd` returns [`iox.ErrWouldBlock`](https://pkg.go.dev/code.hybscloud.com/iox#ErrWouldBlock). Keep the pending work and retry on readiness. `iofd.ErrClosed` signals a closed or invalid descriptor.
- With an empty slice, both methods return `(0, nil)` without checking the descriptor. With a nonempty buffer, a zero-byte read can mean EOF on a stream or an empty datagram.

## Linux handles

### Event counters

A new [`EventFD`](https://man7.org/linux/man-pages/man2/eventfd.2.html) is nonblocking. If the counter is zero, `Wait` returns `iox.ErrWouldBlock` immediately. In an event loop, retry when the descriptor is readable. Here the same goroutine calls `Signal`.

```go
event, err := iofd.NewEventFD(0)
if err != nil {
	panic(err)
}
defer event.Close()

wait := func() {
	count, err := event.Wait()
	switch err {
	case iox.ErrWouldBlock:
		fmt.Println("would block")
	case nil:
		fmt.Println(count)
	default:
		panic(err)
	}
}

wait() // would block
if err := event.Signal(3); err != nil {
	panic(err)
}
wait() // 3
wait() // would block
```

`Signal` adds to the counter. A successful `Wait` reads the total and resets it to zero. With `NewEventFDSemaphore`, each successful read returns `1` and subtracts one.

### Timers

`NewTimerFD` uses the monotonic clock. In an event loop, watch `timer.Fd()` for readability. This standalone example uses `iox.Backoff` to space retries until the one-shot timer expires.

```go
timer, err := iofd.NewTimerFD()
if err != nil {
	panic(err)
}
defer timer.Close()

if err := timer.ArmDuration(100*time.Millisecond, 0); err != nil {
	panic(err)
}
var retry iox.Backoff
for {
	count, err := timer.Expirations()
	if iox.IsWouldBlock(err) {
		retry.Wait()
		continue
	}
	if err != nil {
		panic(err)
	}
	fmt.Println(count) // 1
	break
}
```

A periodic timer can report multiple expirations in one read. [`ArmAt`](https://man7.org/linux/man-pages/man2/timerfd_create.2.html) takes nanoseconds on the timer’s clock. Use `NewTimerFDRealtime` for Unix timestamps.

### Shared memory

Size a `MemFD` before mapping it. Here `Pread` sees the bytes written through the shared mapping without moving the file offset.

```go
file, err := iofd.NewMemFD("buffer")
if err != nil {
	panic(err)
}
defer file.Close()

if err := file.Truncate(4096); err != nil {
	panic(err)
}
region, err := file.Mmap(4096, iofd.PROT_READ|iofd.PROT_WRITE)
if err != nil {
	panic(err)
}
defer region.Unmap()

copy(region.Bytes(), "hello")
var buf [5]byte
n, err := file.Pread(buf[:], 0)
if err != nil {
	panic(err)
}
fmt.Println(string(buf[:n])) // hello
```

Finish all uses of `MappedRegion.Bytes()` and `Ptr()` before `Unmap`. The two `defer` statements release the mapping first, then close the file. Closing the descriptor alone leaves the [mapping](https://man7.org/linux/man-pages/man2/mmap.2.html) in place.

### Processes and signals

A `PidFD` identifies one process even if its PID is later reused. A successful [`GetFD`](https://man7.org/linux/man-pages/man2/pidfd_getfd.2.html) gives the caller a new descriptor to close.

Before using [`SignalFD`](https://www.man7.org/linux/man-pages/man2/signalfd.2.html), block the selected signals on threads that could receive them. `SetMask` changes which signals the descriptor monitors. Serialize it with other `SetMask` and `Mask` calls.

### Constructor flags

| Constructor | Creation flags |
|-------------|---------------|
| `NewEventFD` | `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewEventFDSemaphore` | `EFD_SEMAPHORE`, `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewTimerFD`, `NewTimerFDRealtime`, `NewTimerFDBoottime` | `TFD_NONBLOCK`, `TFD_CLOEXEC` |
| `NewSignalFD` | `SFD_NONBLOCK`, `SFD_CLOEXEC` |
| `NewPidFD` | `PIDFD_NONBLOCK` |
| `NewPidFDBlocking` | `0` |
| `NewMemFD` | `MFD_CLOEXEC` |
| `NewMemFDSealed` | `MFD_CLOEXEC`, `MFD_ALLOW_SEALING` |
| `NewMemFDHugeTLB` | `MFD_CLOEXEC`, `MFD_HUGETLB` |

`pidfd_open` sets `FD_CLOEXEC` even when its flags argument is `0`. `memfd_create` has no flag for nonblocking I/O.

## Interfaces

| Interface | Methods |
|---|---|
| `PollFd` | `Fd` |
| `PollCloser` | `PollFd` + `Close` |
| `Reader` | `Read` |
| `Writer` | `Write` |
| `ReadWriter` | `Reader` + `Writer` |
| `Handle` | `PollCloser` + `ReadWriter` |
| `Signaler` | `PollCloser` + `Signal`, `Wait` |
| `Timer` | `PollCloser` + `Arm`, `Disarm` |

The fixed-size operations on `EventFD`, `TimerFD`, and `SignalFD` allocate no heap memory on success.

## Platform support

| Platform | Core `FD` | Linux handles |
|---|---|---|
| Linux/amd64, Linux/arm64 | Yes | Yes |
| Darwin/arm64, FreeBSD/amd64 | Yes | No |

## Benchmarks

On Linux, `make bench` runs ten 200 ms samples per benchmark with `-cpu=1` and reports time and allocations. Use `make bench BENCH=EventFD` to select the eventfd workloads.

To compare revisions, save the output from each on the same machine with the same kernel and Go version, then run `benchstat before.txt after.txt`. `BenchmarkEventFD_SignalWait` times one signal/wait pair. The timer expiration benchmarks report `retries/op` per completed read.

## License

[MIT](LICENSE)

©2025 [Hayabusa Cloud Co., Ltd.](https://code.hybscloud.com)
