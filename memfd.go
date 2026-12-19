// ©Hayabusa Cloud Co., Ltd. 2025. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build linux

package iofd

import (
	"unsafe"

	"code.hybscloud.com/zcall"
)

// MemFD is an anonymous, memory-backed file on Linux. Use [MemFD.Truncate]
// to size the file before mapping it. To share it with another process,
// pass the descriptor. Do not copy MemFD after first use.
type MemFD struct {
	_    noCopy
	fd   FD
	name string
}

// NewMemFD creates a new memfd with the given name.
// The name is used for debugging (visible in /proc/[pid]/fd/).
// The memfd is created with MFD_CLOEXEC. It is not created nonblocking because
// Linux memfd_create does not provide a nonblocking creation flag.
//
// The file is initially empty; call Truncate to set its size.
func NewMemFD(name string) (*MemFD, error) {
	return newMemFD(name, MFD_CLOEXEC)
}

// NewMemFDSealed creates a new memfd that allows sealing operations.
// The memfd is created with MFD_CLOEXEC and MFD_ALLOW_SEALING.
// Use this when you need to apply seals to prevent modifications.
func NewMemFDSealed(name string) (*MemFD, error) {
	return newMemFD(name, MFD_CLOEXEC|MFD_ALLOW_SEALING)
}

// NewMemFDHugeTLB creates a new memfd backed by huge pages.
// The memfd is created with MFD_CLOEXEC and MFD_HUGETLB.
// This can improve performance for large memory mappings.
// The size must be a multiple of the huge page size.
func NewMemFDHugeTLB(name string) (*MemFD, error) {
	return newMemFD(name, MFD_CLOEXEC|MFD_HUGETLB)
}

func newMemFD(name string, flags uintptr) (*MemFD, error) {
	// The name must be null-terminated for the syscall
	nameBytes := make([]byte, len(name)+1)
	copy(nameBytes, name)
	nameBytes[len(name)] = 0

	fd, errno := zcall.MemfdCreate(
		unsafe.Pointer(unsafe.SliceData(nameBytes)),
		flags,
	)
	if errno != 0 {
		return nil, errFromErrno(errno)
	}
	return &MemFD{fd: FD(fd), name: name}, nil
}

// Fd returns the borrowed descriptor number for [PollFd].
//
//go:nosplit
func (m *MemFD) Fd() int {
	return m.fd.Fd()
}

// Close closes the memfd. Finish all uses of the descriptor first.
// Existing mappings remain until [MappedRegion.Unmap].
func (m *MemFD) Close() error {
	return m.fd.Close()
}

// Raw returns the borrowed descriptor number. Keep the handle open
// until the last use of the number and leave closing it to the owner.
//
//go:nosplit
func (m *MemFD) Raw() int32 {
	return m.fd.Raw()
}

// Name returns the name given at creation.
func (m *MemFD) Name() string {
	return m.name
}

// Read reads from the memfd at the current file offset.
func (m *MemFD) Read(p []byte) (int, error) {
	return m.fd.Read(p)
}

// Write writes to the memfd at the current file offset.
func (m *MemFD) Write(p []byte) (int, error) {
	return m.fd.Write(p)
}

// Pread reads from the memfd at the specified offset without changing the file position.
func (m *MemFD) Pread(p []byte, offset int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	raw := m.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	iov := zcall.Iovec{Base: unsafe.SliceData(p), Len: uint64(len(p))}
	n, errno := zcall.Preadv(uintptr(raw), unsafe.Pointer(&iov), 1, offset)
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return int(n), nil
}

// Pwrite writes to the memfd at the specified offset without changing the file position.
func (m *MemFD) Pwrite(p []byte, offset int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	raw := m.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	iov := zcall.Iovec{Base: unsafe.SliceData(p), Len: uint64(len(p))}
	n, errno := zcall.Pwritev(uintptr(raw), unsafe.Pointer(&iov), 1, offset)
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return int(n), nil
}

// Truncate sets the size of the memfd.
// If the new size is larger, the extended area is zero-filled.
// If smaller, data beyond the new size is discarded.
func (m *MemFD) Truncate(size int64) error {
	raw := m.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	_, errno := zcall.Syscall4(zcall.SYS_FTRUNCATE, uintptr(raw), uintptr(size), 0, 0)
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// Size returns the current size of the memfd.
func (m *MemFD) Size() (int64, error) {
	raw := m.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	var stat statBuf
	_, errno := zcall.Syscall4(zcall.SYS_FSTAT, uintptr(raw), uintptr(unsafe.Pointer(&stat)), 0, 0)
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return stat.size, nil
}

// statBuf is a minimal struct stat for extracting file size.
// st_size is at offset 48 on all 64-bit architectures (amd64, arm64, riscv64, loong64).
// Kernel struct stat is 144 bytes on x86_64, 128 bytes on arm64/riscv64/loong64 (asm-generic).
// The Go struct is always 144 bytes; on arm64/riscv64/loong64 fstat writes 128 bytes
// into the 144-byte buffer, leaving 16 trailing bytes as unused stack padding.
type statBuf struct {
	_    [48]byte // fields before st_size
	size int64    // st_size at offset 48
	_    [88]byte // remaining fields
}

// Compile-time size and offset checks for statBuf.
// Buffer is sized to the largest variant (x86_64, 144 bytes).
// st_size is at offset 48 on all 64-bit architectures.
var _ [144]byte = [unsafe.Sizeof(statBuf{})]byte{}
var _ [48]byte = [unsafe.Offsetof(statBuf{}.size)]byte{}

// Seal applies seals to prevent certain operations.
// This is only available if the memfd was created with MFD_ALLOW_SEALING.
//
// Once a seal is applied, it cannot be removed.
func (m *MemFD) Seal(seals uint) error {
	raw := m.fd.Raw()
	if raw < 0 {
		return ErrClosed
	}
	_, errno := zcall.Syscall4(SYS_FCNTL, uintptr(raw), F_ADD_SEALS, uintptr(seals), 0)
	if errno != 0 {
		return errFromErrno(errno)
	}
	return nil
}

// Seals returns the current seal flags.
func (m *MemFD) Seals() (uint, error) {
	raw := m.fd.Raw()
	if raw < 0 {
		return 0, ErrClosed
	}
	seals, errno := zcall.Syscall4(SYS_FCNTL, uintptr(raw), F_GET_SEALS, 0, 0)
	if errno != 0 {
		return 0, errFromErrno(errno)
	}
	return uint(seals), nil
}

// MappedRegion is a shared mapping of a [MemFD]. Closing the descriptor
// leaves the mapping in place. Call [MappedRegion.Unmap] after all users
// of the mapping have finished.
type MappedRegion struct {
	ptr    unsafe.Pointer
	length uintptr
}

// Ptr returns the base pointer of the mapped region.
// Finish using it before [MappedRegion.Unmap].
//
//go:nosplit
func (r *MappedRegion) Ptr() unsafe.Pointer {
	return r.ptr
}

// Len returns the length of the mapped region in bytes.
//
//go:nosplit
func (r *MappedRegion) Len() int {
	return int(r.length)
}

// Bytes returns a slice backed by the mapping. Synchronize conflicting
// accesses to the bytes. All uses of the slice and its subslices must
// finish before [MappedRegion.Unmap].
func (r *MappedRegion) Bytes() []byte {
	return unsafe.Slice((*byte)(r.ptr), r.length)
}

// Unmap releases the mapping and invalidates all pointers and slices
// into it. On failure the region retains its address and length.
func (r *MappedRegion) Unmap() error {
	if r.ptr == nil {
		return nil
	}
	errno := zcall.Munmap(r.ptr, r.length)
	if errno != 0 {
		return errFromErrno(errno)
	}
	r.ptr = nil
	r.length = 0
	return nil
}

// Mmap creates a shared mapping of length bytes at offset zero.
// Size the file first with [MemFD.Truncate]. For prot, use PROT_READ,
// PROT_WRITE or both. Release the mapping with [MappedRegion.Unmap]
// when done, even if the descriptor has already been closed.
func (m *MemFD) Mmap(length int, prot int) (*MappedRegion, error) {
	return m.MmapAt(length, prot, 0)
}

// MmapAt works like [MemFD.Mmap] at a page-aligned file offset.
func (m *MemFD) MmapAt(length int, prot int, offset int64) (*MappedRegion, error) {
	raw := m.fd.Raw()
	if raw < 0 {
		return nil, ErrClosed
	}
	if length <= 0 {
		return nil, ErrInvalidParam
	}
	ptr, errno := zcall.Mmap(nil, uintptr(length), uintptr(prot),
		MAP_SHARED, uintptr(raw), uintptr(offset))
	if errno != 0 {
		return nil, errFromErrno(errno)
	}
	return &MappedRegion{ptr: ptr, length: uintptr(length)}, nil
}

// Valid reports whether the stored descriptor number is nonnegative.
// As with [FD.Valid], the result does not keep the descriptor open.
//
//go:nosplit
func (m *MemFD) Valid() bool {
	return m.fd.Valid()
}

// memfd flags
const (
	MFD_CLOEXEC       = 0x1
	MFD_ALLOW_SEALING = 0x2
	MFD_HUGETLB       = 0x4
	MFD_NOEXEC_SEAL   = 0x8
	MFD_EXEC          = 0x10
)

// Seal types for memfd
const (
	F_SEAL_SEAL         = 0x1  // Prevent further seals
	F_SEAL_SHRINK       = 0x2  // Prevent shrinking
	F_SEAL_GROW         = 0x4  // Prevent growing
	F_SEAL_WRITE        = 0x8  // Prevent writes
	F_SEAL_FUTURE_WRITE = 0x10 // Prevent future writes (allows current mappings)
)

// fcntl commands for sealing
const (
	F_ADD_SEALS = 1033
	F_GET_SEALS = 1034
)

// Memory protection flags for Mmap.
const (
	PROT_NONE  = 0x0
	PROT_READ  = 0x1
	PROT_WRITE = 0x2
	PROT_EXEC  = 0x4
)

// Memory mapping flags.
const (
	MAP_SHARED  = 0x1
	MAP_PRIVATE = 0x2
)

// Compile-time interface assertions
var (
	_ PollFd     = (*MemFD)(nil)
	_ PollCloser = (*MemFD)(nil)
	_ Handle     = (*MemFD)(nil)
)
