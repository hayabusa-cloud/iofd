// ©Hayabusa Cloud Co., Ltd. 2025. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package iofd

// PollFd provides a borrowed descriptor number.
type PollFd interface {
	// Fd returns a number that the caller may use while the owner
	// keeps the resource open. The caller must not close it separately.
	Fd() int
}

// PollCloser extends PollFd with the ability to close the resource.
type PollCloser interface {
	PollFd
	// Close releases the underlying file descriptor.
	// Call Close only after in-flight users of the descriptor are drained.
	// After Close returns, Fd() behavior is undefined.
	Close() error
}

// Reader is an interface for reading from a file descriptor.
type Reader interface {
	// Read reads up to len(p) bytes into p.
	// Returns the number of bytes read and any error encountered.
	// Returns iox.ErrWouldBlock if the resource is not ready.
	Read(p []byte) (n int, err error)
}

// Writer writes to a file descriptor.
type Writer interface {
	// Write returns the number of bytes written and any error.
	// A short write can succeed. If the descriptor would block,
	// Write returns iox.ErrWouldBlock.
	Write(p []byte) (n int, err error)
}

// ReadWriter combines Reader and Writer interfaces.
type ReadWriter interface {
	Reader
	Writer
}

// Handle represents a generic kernel handle with full I/O capabilities.
type Handle interface {
	PollCloser
	ReadWriter
}

// Signaler is an interface for signaling mechanisms like eventfd.
type Signaler interface {
	PollCloser
	// Signal increments the eventfd counter by the given value.
	// Returns iox.ErrWouldBlock if the counter would overflow.
	Signal(val uint64) error
	// Wait reads the counter. In semaphore mode it consumes one unit.
	// Returns iox.ErrWouldBlock if the counter is zero.
	Wait() (uint64, error)
}

// Timer is an interface for timer handles like timerfd.
type Timer interface {
	PollCloser
	// Arm sets the first delay and repeat interval in nanoseconds.
	// A zero initial delay disarms the timer. A zero interval selects one shot.
	Arm(initial, interval int64) error
	// Disarm stops the timer.
	Disarm() error
}
