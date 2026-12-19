// ©Hayabusa Cloud Co., Ltd. 2025. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build linux

package iofd

import (
	"code.hybscloud.com/zcall"
)

// PidFD identifies one Linux process, even if its numeric PID is later
// reused. The descriptor becomes readable when the process exits.
// Do not copy PidFD after first use.
type PidFD struct {
	_   noCopy
	fd  FD
	pid int
}

// NewPidFD creates a new pidfd for the specified process ID.
// The pidfd is created with PIDFD_NONBLOCK. pidfd_open sets close-on-exec.
//
// Returns an error if the process does not exist or if pidfd is not supported.
func NewPidFD(pid int) (*PidFD, error) {
	return newPidFD(pid, PIDFD_NONBLOCK)
}

// NewPidFDBlocking creates a new pidfd for the specified process ID
// without the PIDFD_NONBLOCK flag. pidfd_open still sets close-on-exec.
func NewPidFDBlocking(pid int) (*PidFD, error) {
	return newPidFD(pid, 0)
}

func newPidFD(pid int, flags uintptr) (*PidFD, error) {
	if pid <= 0 {
		return nil, ErrInvalidParam
	}
	fd, errno := zcall.PidfdOpen(uintptr(pid), flags)
	if errno != 0 {
		return nil, errFromErrno(errno)
	}
	return &PidFD{fd: FD(fd), pid: pid}, nil
}

// Fd returns the borrowed descriptor number for [PollFd].
//
//go:nosplit
func (p *PidFD) Fd() int {
	return p.fd.Fd()
}

// Close closes the pidfd. Finish all uses of the descriptor first.
func (p *PidFD) Close() error {
	return p.fd.Close()
}

// Raw returns the borrowed descriptor number. Keep the handle open
// until the last use of the number and leave closing it to the owner.
//
//go:nosplit
func (p *PidFD) Raw() int32 {
	return p.fd.Raw()
}

// PID returns the process ID this pidfd refers to.
// Note: The PID value may be reused by a new process after the original exits,
// but the pidfd still refers to the original process instance.
func (p *PidFD) PID() int {
	return p.pid
}

// SendSignal sends a signal to the process.
// This is race-free with respect to PID reuse.
//
// sig is the signal number to send (e.g., SIGTERM, SIGKILL).
// Returns nil on success.
func (p *PidFD) SendSignal(sig int) error {
	raw := p.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	errno := zcall.PidfdSendSignal(uintptr(raw), uintptr(sig), nil, 0)
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// GetFD duplicates targetFD from the target process into the caller's
// process. Linux checks permission using PTRACE_MODE_ATTACH_REALCREDS.
// The caller owns the new close-on-exec descriptor. It shares the open
// file description with targetFD, as with [FD.Dup].
func (p *PidFD) GetFD(targetFD int) (FD, error) {
	raw := p.fd.Raw()
	if raw < 0 {
		return InvalidFD, ErrClosed
	}
	newfd, errno := zcall.PidfdGetfd(uintptr(raw), uintptr(targetFD), 0)
	if errno != 0 {
		return InvalidFD, errFromErrno(errno)
	}
	return FD(newfd), nil
}

// Valid reports whether the stored descriptor number is nonnegative.
// As with [FD.Valid], the result does not keep the descriptor open.
//
//go:nosplit
func (p *PidFD) Valid() bool {
	return p.fd.Valid()
}

// pidfd flags
const (
	PIDFD_NONBLOCK = 0x800
)

// Compile-time interface assertions
var (
	_ PollFd     = (*PidFD)(nil)
	_ PollCloser = (*PidFD)(nil)
)
