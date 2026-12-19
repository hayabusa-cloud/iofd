// ©Hayabusa Cloud Co., Ltd. 2025. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build unix

package iofd

import (
	"sync/atomic"

	"code.hybscloud.com/iox"
	"code.hybscloud.com/zcall"
)

// noCopy may be added to structs which must not be copied after first use.
// This is detected by go vet.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// FD holds a file descriptor number. Its zero value refers to descriptor 0.
// Use [InvalidFD] for an uninitialized slot.
//
// Share a *FD so all callers observe the same [FD.Close]. A copy keeps the
// old number after the original closes. Closing that copy can close an
// unrelated file if the kernel has reused the number. Use [FD.Dup] when
// another caller needs to close a descriptor independently.
type FD int32

// InvalidFD represents an invalid file descriptor.
const InvalidFD FD = -1

// NewFD wraps a valid descriptor number without duplicating it.
// Call [FD.Close] only if the owner transferred the descriptor to you.
// For a borrowed number, keep the owner open throughout its use.
func NewFD(fd int) FD {
	return FD(fd)
}

// Raw atomically loads the descriptor number, or -1 after [FD.Close].
// Keep fd open while using the number and leave closing it to the owner.
//
//go:nosplit
func (fd *FD) Raw() int32 {
	return atomic.LoadInt32((*int32)(fd))
}

// Fd returns the borrowed descriptor number as an int for [PollFd].
// Keep fd open until the last use of the number.
//
//go:nosplit
func (fd *FD) Fd() int {
	return int(fd.Raw())
}

// Valid reports whether the stored number is nonnegative.
// It neither checks the kernel descriptor table nor keeps fd open.
//
//go:nosplit
func (fd *FD) Valid() bool {
	return fd.Raw() >= 0
}

// Close atomically replaces the number in fd with -1 before closing the
// descriptor. Later calls on the same variable return nil, even if the
// first call reported an error.
//
// Before calling Close, stop new operations and wait for all users of fd
// and its borrowed number to finish. Close does not wait for them.
func (fd *FD) Close() error {
	// Atomically swap to -1 to prevent double-close
	old := atomic.SwapInt32((*int32)(fd), -1)
	if old < 0 {
		return nil // Already closed
	}
	errno := zcall.Close(uintptr(old))
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// Read makes one attempt to read up to len(p) bytes. An empty p returns
// (0, nil) without a system call. A nonblocking read that would block
// returns (0, iox.ErrWouldBlock).
//
// With a nonempty p, Read preserves a successful zero count as (0, nil).
// On a stream socket this indicates EOF. A datagram can be empty, so the
// caller must interpret zero according to the descriptor type.
func (fd *FD) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	raw := fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	n, errno := zcall.Read(uintptr(raw), p)
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return int(n), nil
}

// Write makes one attempt to write p. A successful write may return
// fewer than len(p) bytes with a nil error. An empty p returns (0, nil)
// without a system call. A nonblocking write that would block returns
// (0, iox.ErrWouldBlock).
func (fd *FD) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	raw := fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	n, errno := zcall.Write(uintptr(raw), p)
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return int(n), nil
}

// SetNonblock sets or clears O_NONBLOCK on the open file description.
// The change applies to all duplicates.
func (fd *FD) SetNonblock(nonblock bool) error {
	raw := fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	// Get current flags
	flags, errno := zcall.Syscall4(SYS_FCNTL, uintptr(raw), F_GETFL, 0, 0)
	if errno != 0 {
		return errFromErrno(errno)
	}
	// Modify flags
	if nonblock {
		flags |= O_NONBLOCK
	} else {
		flags &^= O_NONBLOCK
	}
	// Set new flags
	_, errno = zcall.Syscall4(SYS_FCNTL, uintptr(raw), F_SETFL, flags, 0)
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// SetCloexec sets or clears FD_CLOEXEC on this descriptor alone.
func (fd *FD) SetCloexec(cloexec bool) error {
	raw := fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	// Get current flags
	flags, errno := zcall.Syscall4(SYS_FCNTL, uintptr(raw), F_GETFD, 0, 0)
	if errno != 0 {
		return errFromErrno(errno)
	}
	// Modify flags
	if cloexec {
		flags |= FD_CLOEXEC
	} else {
		flags &^= FD_CLOEXEC
	}
	// Set new flags
	_, errno = zcall.Syscall4(SYS_FCNTL, uintptr(raw), F_SETFD, flags, 0)
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// Dup returns a new descriptor with FD_CLOEXEC set. It shares the file
// offset and file status flags with fd. Close each descriptor separately.
func (fd *FD) Dup() (FD, error) {
	raw := fd.Raw()
	if raw < 0 {
		return InvalidFD, ErrClosed
	}
	// Use fcntl F_DUPFD_CLOEXEC for atomic dup with CLOEXEC.
	newfd, errno := zcall.Syscall4(SYS_FCNTL, uintptr(raw), F_DUPFD_CLOEXEC, 0, 0)
	if errno != 0 {
		return InvalidFD, errFromErrno(errno)
	}
	return FD(newfd), nil
}

// errFromErrno converts a zcall errno to a semantic error.
func errFromErrno(errno uintptr) error {
	if errno == 0 {
		return nil
	}
	e := zcall.Errno(errno)
	switch e {
	case zcall.EAGAIN:
		return iox.ErrWouldBlock
	case zcall.EBADF:
		return ErrClosed
	case zcall.EINVAL:
		return ErrInvalidParam
	case zcall.EINTR:
		return ErrInterrupted
	case zcall.ENOMEM:
		return ErrNoMemory
	case zcall.EACCES, zcall.EPERM:
		return ErrPermission
	default:
		return e
	}
}

// Compile-time interface assertions
var (
	_ PollFd     = (*FD)(nil)
	_ PollCloser = (*FD)(nil)
	_ Handle     = (*FD)(nil)
)
