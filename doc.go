// ©Hayabusa Cloud Co., Ltd. 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

// Package iofd wraps file descriptors on Linux, Darwin and FreeBSD.
// Linux also provides handles for event counters, timers, processes,
// memory-backed files and signals.
//
// # Descriptor ownership
//
// [NewFD] wraps a descriptor number. If the caller takes ownership, it
// closes that descriptor after the last use. For a borrowed number, the
// original owner remains responsible for closing it.
//
// Share a pointer to an [FD] so all users observe the same close.
// Copying an open FD leaves two variables holding the same number.
// After one closes it, the kernel can reuse that number for another file.
// [FD.Dup] creates a separately closable descriptor that shares the file
// offset and file status flags with the original.
//
// Stop new work and finish all operations using the descriptor, including
// uses of [FD.Fd] and [FD.Raw] results, before calling [FD.Close].
// [FD.Valid] checks only whether the stored number is nonnegative.
// Repeated calls to Close on the same FD variable return nil.
//
// # Nonblocking I/O
//
// System calls go through [code.hybscloud.com/zcall] and bypass Go's
// syscall scheduling hooks. A blocking call can delay other goroutines.
// On [iox.ErrWouldBlock], keep the operation pending and retry when the
// descriptor is ready. For a short stream write, advance by the number
// of bytes written before trying again.
//
// On Linux, EventFD, TimerFD and SignalFD start in nonblocking mode.
// Their fixed-size operations use caller or stack storage on success.
// An empty event counter makes Wait return immediately with
// iox.ErrWouldBlock. Signal adds to the counter, and a successful Wait
// reads and resets it in normal mode.
package iofd
