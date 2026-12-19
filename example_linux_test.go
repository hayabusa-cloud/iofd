// ©Hayabusa Cloud Co., Ltd. 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build linux

package iofd_test

import (
	"fmt"
	"time"

	"code.hybscloud.com/iofd"
	"code.hybscloud.com/iox"
)

// The two descriptors share a file offset. Each has its own lifetime.
func ExampleFD_Dup() {
	file, err := iofd.NewMemFD("example")
	if err != nil {
		panic(err)
	}
	defer file.Close()

	// Pwrite leaves the shared offset at zero.
	if n, err := file.Pwrite([]byte("ab"), 0); err != nil || n != 2 {
		panic(fmt.Sprintf("Pwrite returned (%d, %v)", n, err))
	}

	// Borrow the original number and take ownership of the duplicate.
	fd := iofd.NewFD(file.Fd())
	dup, err := fd.Dup()
	if err != nil {
		panic(err)
	}
	defer dup.Close()

	var buf [2]byte
	n, err := fd.Read(buf[:1])
	if err != nil {
		panic(err)
	}
	if written, err := dup.Write(buf[:n]); err != nil || written != n {
		panic(fmt.Sprintf("Write returned (%d, %v)", written, err))
	}

	// The read advanced the offset, so the write replaced the second byte.
	n, err = file.Pread(buf[:], 0)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(buf[:n]))
	// Output:
	// aa
}

// Wait returns immediately when the counter is empty. A successful read
// resets the counter, so the next call would block again.
func ExampleEventFD_Wait() {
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

	wait()
	if err := event.Signal(3); err != nil {
		panic(err)
	}
	wait()
	wait()
	// Output:
	// would block
	// 3
	// would block
}

// Without a poller, a standalone caller can space retries with iox.Backoff.
func ExampleTimerFD_Expirations() {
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
		fmt.Println(count)
		break
	}
	// Output:
	// 1
}

// Pread sees the bytes written through the shared mapping.
func ExampleMemFD_Mmap() {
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
	fmt.Println(string(buf[:n]))
	// Output:
	// hello
}
