// ©Hayabusa Cloud Co., Ltd. 2025. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build linux

package iofd

import (
	"unsafe"

	"code.hybscloud.com/iox"
	"code.hybscloud.com/zcall"
)

// EventFD is a nonblocking Linux event counter. [EventFD.Signal] adds to
// the counter. [EventFD.Wait] consumes the entire count in normal mode
// or one unit in semaphore mode. Share the pointer between users and
// wait for all of them to finish before closing it.
// Do not copy EventFD after first use.
type EventFD struct {
	_  noCopy
	fd FD
}

// NewEventFD creates a nonblocking, close-on-exec counter.
// With initval zero, [EventFD.Wait] returns iox.ErrWouldBlock until signaled.
func NewEventFD(initval uint) (*EventFD, error) {
	return newEventFD(initval, EFD_NONBLOCK|EFD_CLOEXEC)
}

// NewEventFDSemaphore creates a new eventfd in semaphore mode.
// The eventfd is created with EFD_SEMAPHORE, EFD_NONBLOCK, and EFD_CLOEXEC.
// In semaphore mode, reads decrement the counter by 1 instead of resetting it.
func NewEventFDSemaphore(initval uint) (*EventFD, error) {
	return newEventFD(initval, EFD_SEMAPHORE|EFD_NONBLOCK|EFD_CLOEXEC)
}

func newEventFD(initval uint, flags uintptr) (*EventFD, error) {
	fd, errno := zcall.Eventfd2(uintptr(initval), flags)
	if errno != 0 {
		return nil, errFromErrno(errno)
	}
	return &EventFD{fd: FD(fd)}, nil
}

// Fd returns the borrowed descriptor number for [PollFd].
//
//go:nosplit
func (e *EventFD) Fd() int {
	return e.fd.Fd()
}

// Close closes the eventfd. Finish all uses of the descriptor first.
func (e *EventFD) Close() error {
	return e.fd.Close()
}

// Valid reports whether the stored descriptor number is nonnegative.
// As with [FD.Valid], the result does not keep the descriptor open.
//
//go:nosplit
func (e *EventFD) Valid() bool {
	return e.fd.Valid()
}

// Raw returns the borrowed descriptor number. Keep the handle open
// until the last use of the number and leave closing it to the owner.
//
//go:nosplit
func (e *EventFD) Raw() int32 {
	return e.fd.Raw()
}

// Signal adds val to the counter. A zero val is a no-op.
// The largest permitted value is 2^64 - 2. Signal returns [ErrInvalidParam]
// for 2^64 - 1 and iox.ErrWouldBlock if the sum would exceed the limit.
// On success, Signal allocates no heap memory.
func (e *EventFD) Signal(val uint64) error {
	if val == 0 {
		return nil
	}
	raw := e.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	_, errno := zcall.Write(uintptr(raw), unsafe.Slice((*byte)(unsafe.Pointer(&val)), 8))
	if errno != 0 {
		if errno == uintptr(zcall.EAGAIN) {
			return iox.ErrWouldBlock
		}
		return errFromErrno(errno)
	}
	return nil
}

// Wait reads the counter without blocking. If it is zero, Wait returns
// (0, iox.ErrWouldBlock). Otherwise Wait returns the count and resets it
// to zero. In semaphore mode it returns 1 and subtracts one instead.
// On success, Wait allocates no heap memory.
func (e *EventFD) Wait() (uint64, error) {
	raw := e.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	var val uint64
	_, errno := zcall.Read(uintptr(raw), unsafe.Slice((*byte)(unsafe.Pointer(&val)), 8))
	if errno != 0 {
		if errno == uintptr(zcall.EAGAIN) {
			return 0, iox.ErrWouldBlock
		}
		return 0, errFromErrno(errno)
	}
	return val, nil
}

// WaitInto behaves like [EventFD.Wait] and stores the result in *val
// on success. The caller must supply a non-nil pointer.
func (e *EventFD) WaitInto(val *uint64) error {
	raw := e.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	_, errno := zcall.Read(uintptr(raw), unsafe.Slice((*byte)(unsafe.Pointer(val)), 8))
	if errno != 0 {
		if errno == uintptr(zcall.EAGAIN) {
			return iox.ErrWouldBlock
		}
		return errFromErrno(errno)
	}
	return nil
}

// Read reads the eventfd counter into p.
// p must be at least 8 bytes. Only the first 8 bytes are used.
// This is a lower-level interface; prefer Wait() for typical usage.
// Returns iox.ErrWouldBlock if the counter is zero.
func (e *EventFD) Read(p []byte) (int, error) {
	if len(p) < 8 {
		return 0, ErrInvalidParam
	}
	raw := e.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	n, errno := zcall.Read(uintptr(raw), p[:8])
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return int(n), nil
}

// Write writes a value to the eventfd from p.
// p must be at least 8 bytes containing a native-endian uint64.
// This is a lower-level interface; prefer Signal() for typical usage.
// Returns iox.ErrWouldBlock if the counter would overflow.
func (e *EventFD) Write(p []byte) (int, error) {
	if len(p) < 8 {
		return 0, ErrInvalidParam
	}
	raw := e.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	n, errno := zcall.Write(uintptr(raw), p[:8])
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return int(n), nil
}

// eventfd flags
const (
	EFD_SEMAPHORE = 0x1
	EFD_CLOEXEC   = 0x80000
	EFD_NONBLOCK  = 0x800
)

// Compile-time interface assertions
var (
	_ PollFd     = (*EventFD)(nil)
	_ PollCloser = (*EventFD)(nil)
	_ Signaler   = (*EventFD)(nil)
	_ Reader     = (*EventFD)(nil)
	_ Writer     = (*EventFD)(nil)
)
