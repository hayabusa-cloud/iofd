// ©Hayabusa Cloud Co., Ltd. 2025. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build linux

package iofd

import (
	"time"
	"unsafe"

	"code.hybscloud.com/iox"
	"code.hybscloud.com/zcall"
)

// TimerFD represents a Linux timerfd file descriptor.
// It provides a high-resolution timer that can be monitored via poll/epoll/io_uring.
//
// TimerFD is created with TFD_NONBLOCK and TFD_CLOEXEC by default.
// Do not copy TimerFD after first use.
type TimerFD struct {
	_  noCopy
	fd FD
}

// NewTimerFD creates a new timerfd using CLOCK_MONOTONIC.
// The timerfd is created with TFD_NONBLOCK and TFD_CLOEXEC.
// The timer is initially disarmed.
func NewTimerFD() (*TimerFD, error) {
	return newTimerFD(CLOCK_MONOTONIC, TFD_NONBLOCK|TFD_CLOEXEC)
}

// NewTimerFDRealtime creates a new timerfd using CLOCK_REALTIME.
// The timerfd is created with TFD_NONBLOCK and TFD_CLOEXEC.
// Use this for wall-clock time that adjusts with system time changes.
func NewTimerFDRealtime() (*TimerFD, error) {
	return newTimerFD(CLOCK_REALTIME, TFD_NONBLOCK|TFD_CLOEXEC)
}

// NewTimerFDBoottime creates a new timerfd using CLOCK_BOOTTIME.
// The timerfd is created with TFD_NONBLOCK and TFD_CLOEXEC.
// This clock includes time spent in suspend.
func NewTimerFDBoottime() (*TimerFD, error) {
	return newTimerFD(CLOCK_BOOTTIME, TFD_NONBLOCK|TFD_CLOEXEC)
}

func newTimerFD(clockid, flags uintptr) (*TimerFD, error) {
	fd, errno := zcall.TimerfdCreate(clockid, flags)
	if errno != 0 {
		return nil, errFromErrno(errno)
	}
	return &TimerFD{fd: FD(fd)}, nil
}

// Fd returns the borrowed descriptor number for [PollFd].
//
//go:nosplit
func (t *TimerFD) Fd() int {
	return t.fd.Fd()
}

// Close closes the timerfd. Finish all uses of the descriptor first.
func (t *TimerFD) Close() error {
	return t.fd.Close()
}

// Valid reports whether the stored descriptor number is nonnegative.
// As with [FD.Valid], the result does not keep the descriptor open.
//
//go:nosplit
func (t *TimerFD) Valid() bool {
	return t.fd.Valid()
}

// Raw returns the borrowed descriptor number. Keep the handle open
// until the last use of the number and leave closing it to the owner.
//
//go:nosplit
func (t *TimerFD) Raw() int32 {
	return t.fd.Raw()
}

// Arm sets the timer to expire after initial nanoseconds.
// If interval is non-zero, the timer repeats with that interval (in nanoseconds).
//
// Parameters:
//   - initial: time until first expiration in nanoseconds (0 disarms)
//   - interval: interval for periodic timer in nanoseconds (0 for one-shot)
//
// On the success path, Arm does not allocate heap memory.
func (t *TimerFD) Arm(initial, interval int64) error {
	raw := t.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	newValue := itimerspec{
		interval: timespec{
			sec:  interval / 1e9,
			nsec: interval % 1e9,
		},
		value: timespec{
			sec:  initial / 1e9,
			nsec: initial % 1e9,
		},
	}
	errno := zcall.TimerfdSettime(
		uintptr(raw),
		0, // relative time
		unsafe.Pointer(&newValue),
		nil, // don't need old value
	)
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// ArmAt sets an absolute deadline in nanoseconds on the timer's clock.
// Use Unix nanoseconds only with [NewTimerFDRealtime]. [NewTimerFD] uses
// CLOCK_MONOTONIC and [NewTimerFDBoottime] uses CLOCK_BOOTTIME.
//
// A zero deadline disarms the timer. A zero interval selects one shot.
// A positive interval gives the repeat period in nanoseconds.
// On success, ArmAt allocates no heap memory.
func (t *TimerFD) ArmAt(deadline, interval int64) error {
	raw := t.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	newValue := itimerspec{
		interval: timespec{
			sec:  interval / 1e9,
			nsec: interval % 1e9,
		},
		value: timespec{
			sec:  deadline / 1e9,
			nsec: deadline % 1e9,
		},
	}
	errno := zcall.TimerfdSettime(
		uintptr(raw),
		TFD_TIMER_ABSTIME,
		unsafe.Pointer(&newValue),
		nil,
	)
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// ArmDuration is a convenience method that arms the timer using time.Duration.
func (t *TimerFD) ArmDuration(initial, interval time.Duration) error {
	return t.Arm(initial.Nanoseconds(), interval.Nanoseconds())
}

// Disarm stops the timer.
func (t *TimerFD) Disarm() error {
	return t.Arm(0, 0)
}

// Expirations returns the number of expirations since the timer was last
// armed or successfully read, whichever happened later. A periodic timer
// can report several expirations in one read. If none are pending,
// Expirations returns (0, iox.ErrWouldBlock).
// On success, Expirations allocates no heap memory.
func (t *TimerFD) Expirations() (uint64, error) {
	raw := t.fd.Raw()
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

// ExpirationsInto behaves like [TimerFD.Expirations] and stores the result
// in *count on success. The caller must supply a non-nil pointer.
func (t *TimerFD) ExpirationsInto(count *uint64) error {
	raw := t.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	_, errno := zcall.Read(uintptr(raw), unsafe.Slice((*byte)(unsafe.Pointer(count)), 8))
	if errno != 0 {
		if errno == uintptr(zcall.EAGAIN) {
			return iox.ErrWouldBlock
		}
		return errFromErrno(errno)
	}
	return nil
}

// Read reads expiration count into the provided buffer.
// Implements io.Reader interface.
// p must be at least 8 bytes.
// Returns iox.ErrWouldBlock if no expirations have occurred.
func (t *TimerFD) Read(p []byte) (int, error) {
	if len(p) < 8 {
		return 0, ErrInvalidParam
	}
	raw := t.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	n, errno := zcall.Read(uintptr(raw), p[:8])
	if errno != 0 {
		if errno == uintptr(zcall.EAGAIN) {
			return 0, iox.ErrWouldBlock
		}
		return 0, errFromErrno(errno)
	}
	return int(n), nil
}

// GetTime returns the current timer setting.
// Returns (remaining time until expiration, interval) in nanoseconds.
// On the success path, GetTime does not allocate heap memory.
func (t *TimerFD) GetTime() (remaining, interval int64, err error) {
	raw := t.fd.Raw()
	if raw < 0 {
		return 0, 0, ErrClosed
	}
	var curr itimerspec
	errno := zcall.TimerfdGettime(uintptr(raw), unsafe.Pointer(&curr))
	if errno != 0 {
		return 0, 0, errFromErrno(errno)
	}
	remaining = curr.value.sec*1e9 + curr.value.nsec
	interval = curr.interval.sec*1e9 + curr.interval.nsec
	return remaining, interval, nil
}

// GetTimeDuration is a convenience method that returns timer settings as time.Duration.
// Symmetric to ArmDuration().
func (t *TimerFD) GetTimeDuration() (remaining, interval time.Duration, err error) {
	r, i, err := t.GetTime()
	return time.Duration(r), time.Duration(i), err
}

// timespec matches struct timespec in Linux.
type timespec struct {
	sec  int64
	nsec int64
}

// itimerspec matches struct itimerspec in Linux.
type itimerspec struct {
	interval timespec
	value    timespec
}

// Clock IDs
const (
	CLOCK_REALTIME  = 0
	CLOCK_MONOTONIC = 1
	CLOCK_BOOTTIME  = 7
)

// timerfd flags
const (
	TFD_CLOEXEC       = 0x80000
	TFD_NONBLOCK      = 0x800
	TFD_TIMER_ABSTIME = 0x1
)

// Compile-time interface assertions
var (
	_ PollFd     = (*TimerFD)(nil)
	_ PollCloser = (*TimerFD)(nil)
	_ Timer      = (*TimerFD)(nil)
	_ Reader     = (*TimerFD)(nil)
)
