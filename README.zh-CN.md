# iofd

[![Go Reference](https://pkg.go.dev/badge/code.hybscloud.com/iofd.svg)](https://pkg.go.dev/code.hybscloud.com/iofd)
[![Benchmarks](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml/badge.svg)](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml)
[![Codecov](https://codecov.io/gh/hayabusa-cloud/iofd/graph/badge.svg)](https://codecov.io/gh/hayabusa-cloud/iofd)
[![License: MIT](https://img.shields.io/badge/License-MIT.svg)](LICENSE)

适用于 Linux、Darwin 和 FreeBSD 的 Go 文件描述符包。

[English](README.md) | **简体中文** | [Español](README.es.md) | [日本語](README.ja.md) | [Français](README.fr.md)

## 概述

`iofd` 是一个管理 Unix 文件描述符及其生命周期的 Go 包。文件描述符是一个整数，进程用它来标识已打开的文件、套接字等资源。

例如，事件循环需要监视套接字，等待数据到达。只要所有者在此期间保持描述符打开，事件循环就可以通过 `PollFd` 接口唯一的方法 `Fd()` 借用描述符编号。如果原描述符关闭后仍需继续监视，可以先调用 `FD.Dup`，把新描述符交给事件循环。两个描述符指向同一个套接字，事件循环可以单独关闭自己的描述符。

基本类型 `FD` 还支持读写和修改标志。在 Linux 上，`iofd` 为事件计数器、定时器、进程、内存文件和信号提供了相应的句柄。这些句柄都有 `Fd` 和 `Close` 方法。

## 安装

请使用 Go 1.27 或更高版本。

```sh
go get code.hybscloud.com/iofd
```

在 Linux 上，可在模块根目录执行 `go test -timeout=120s -run '^Example' -v .` 来运行[示例](example_linux_test.go)。

## FD 操作

`NewFD` 封装已有的描述符编号。复制一个打开的 `FD` 时，两个变量保存的是同一个编号。如果通过其中一个变量关闭了描述符，内核又重用了该编号，通过另一个变量关闭描述符就可能误关其他文件。要共享同一个句柄，请传递 `*iofd.FD`。要分别关闭，请调用 `Dup` 创建[另一个描述符](https://man7.org/linux/man-pages/man2/dup.2.html)。

下面的函数接管描述符 `rawFd`，负责在返回时关闭它。它对应的临时文件以读写模式（`O_RDWR`）打开，内容为 `ab`，下一次读取从偏移量 0 开始。

```go
fd := iofd.NewFD(rawFd)
defer fd.Close()

dup, err := fd.Dup() // 两个描述符可分别关闭，共享文件偏移量。
if err != nil {
	return 0, err
}
defer dup.Close()

var buf [1]byte
n, err := fd.Read(buf[:]) // 读出 'a'，共享偏移量变为 1。
if err != nil {
	return 0, err
}
return dup.Write(buf[:n]) // 覆盖 'b'，文件内容变为 "aa"。
```

内核用一条记录保存当前文件位置（偏移量）等信息，这条记录称为打开文件描述（open file description）。`fd` 和 `dup` 共享这条记录。通过 `fd` 读出 `a` 后，偏移量指向第二个字节。此时通过 `dup` 写入 `a` 会覆盖 `b`，写入操作返回 `(1, nil)`，文件内容变为 `aa`。

如果 `rawFd` 是借用的，请省略 `defer fd.Close()`。从调用 `Dup` 到最后一次使用 `fd`，原描述符都应保持打开。借用方只关闭 `dup`。详见[谁负责关闭描述符](agents/close.md)。

| 操作 | 效果 |
|-----------|------|
| `fd.Raw()` | 返回借用的描述符编号（`int32`）。使用该编号期间须保持 `fd` 打开。 |
| `fd.Valid()` | 检查保存的描述符编号是否非负。检查结束后，另一个 goroutine 仍可立即关闭 `fd`。 |
| `fd.SetNonblock(true)` | 为 `fd` 及其所有副本设置非阻塞标志（`O_NONBLOCK`）。 |
| `fd.SetCloexec(true)` | 只为 `fd` 设置执行新程序时关闭的标志（`FD_CLOEXEC`）。`Dup` 会自动为新描述符设置该标志。 |

`Fd()` 以 `int` 类型返回借用的编号。调用 `Close` 前，先停止接受新操作，等所有正在使用描述符或借用其编号的操作结束。`Close` 以原子操作将编号替换为 `-1`。此后在同一个变量上重复调用会返回 `nil`。

### 读写结果

`FD.Read` 和 `FD.Write` 每次最多通过 [`zcall`](https://pkg.go.dev/code.hybscloud.com/zcall) 发起一次系统调用。它们绕过 Go 调度器在系统调用前后的处理，因此一旦阻塞，其他 goroutine 的运行可能会延迟。

- 向字节流写入时，即使没有错误，也可能出现 `n < len(p)`。此时从 `p[n:]` 继续写入。
- 系统调用失败时，方法返回字节数 0 和一个错误。遇到 `EAGAIN` 时，`iofd` 返回 [`iox.ErrWouldBlock`](https://pkg.go.dev/code.hybscloud.com/iox#ErrWouldBlock)。保留待处理的操作，等描述符就绪后重试。`iofd.ErrClosed` 表示描述符已关闭或无效。
- 传入空切片时，两个方法均直接返回 `(0, nil)`，跳过描述符检查。缓冲区非空时，读到 0 字节可能表示字节流结束，也可能表示一个空数据报。

## Linux 专用句柄

### 事件计数器

新建的 [`EventFD`](https://man7.org/linux/man-pages/man2/eventfd.2.html) 处于非阻塞模式。计数器为零时，`Wait` 立即返回 `iox.ErrWouldBlock`。在事件循环中，等描述符可读后再重试。本例在同一个 goroutine 中调用 `Signal`。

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

`Signal` 将指定的值加到计数器上。`Wait` 成功时返回累计值并将计数器清零。使用 `NewEventFDSemaphore` 时，每次成功读取都返回 `1`，计数器减一。

### 定时器

`NewTimerFD` 使用单调时钟。在事件循环中，监听 `timer.Fd()` 的可读事件。本例独立运行，通过 `iox.Backoff` 控制重试间隔，直到单次定时器到期。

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

对于周期定时器，一次读取可能报告多次到期事件。[`ArmAt`](https://man7.org/linux/man-pages/man2/timerfd_create.2.html) 接受以定时器所用时钟为基准的纳秒时间值。要使用 Unix 时间戳，请用 `NewTimerFDRealtime` 创建定时器。

### 共享内存

映射 `MemFD` 前先设置文件大小。本例用 `Pread` 读取通过共享映射写入的字节，文件偏移量保持不变。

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

调用 `Unmap` 之前，先结束对 `MappedRegion.Bytes()` 和 `Ptr()` 返回值的所有访问。示例中的 `defer` 先解除映射，再关闭文件。仅关闭描述符会保留[映射](https://man7.org/linux/man-pages/man2/mmap.2.html)。

### 进程和信号

即使内核随后重用 PID，`PidFD` 仍指向原进程。[`GetFD`](https://man7.org/linux/man-pages/man2/pidfd_getfd.2.html) 成功后，调用方负责关闭新描述符。

使用 [`SignalFD`](https://www.man7.org/linux/man-pages/man2/signalfd.2.html) 之前，在所有可能接收目标信号的线程上屏蔽这些信号。`SetMask` 用于更改描述符监听的信号集合。请将它与其他 `SetMask` 和 `Mask` 调用串行执行。

### 创建标志

| 构造函数 | 创建时的标志 |
|----------|----------|
| `NewEventFD` | `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewEventFDSemaphore` | `EFD_SEMAPHORE`, `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewTimerFD`, `NewTimerFDRealtime`, `NewTimerFDBoottime` | `TFD_NONBLOCK`, `TFD_CLOEXEC` |
| `NewSignalFD` | `SFD_NONBLOCK`, `SFD_CLOEXEC` |
| `NewPidFD` | `PIDFD_NONBLOCK` |
| `NewPidFDBlocking` | `0` |
| `NewMemFD` | `MFD_CLOEXEC` |
| `NewMemFDSealed` | `MFD_CLOEXEC`, `MFD_ALLOW_SEALING` |
| `NewMemFDHugeTLB` | `MFD_CLOEXEC`, `MFD_HUGETLB` |

即使标志参数为 `0`，`pidfd_open` 也会设置 `FD_CLOEXEC`。`memfd_create` 没有用于非阻塞 I/O 的创建标志。

## 接口

| 接口 | 方法 |
|---|---|
| `PollFd` | `Fd` |
| `PollCloser` | `PollFd` + `Close` |
| `Reader` | `Read` |
| `Writer` | `Write` |
| `ReadWriter` | `Reader` + `Writer` |
| `Handle` | `PollCloser` + `ReadWriter` |
| `Signaler` | `PollCloser` + `Signal`, `Wait` |
| `Timer` | `PollCloser` + `Arm`, `Disarm` |

`EventFD`、`TimerFD` 和 `SignalFD` 的定长操作成功时不分配堆内存。

## 平台支持

| 平台 | 基本类型 `FD` | Linux 专用句柄 |
|---|---|---|
| Linux/amd64, Linux/arm64 | 支持 | 支持 |
| Darwin/arm64, FreeBSD/amd64 | 支持 | 不支持 |

## 基准测试

在 Linux 上，`make bench` 使用 `-cpu=1` 为每个基准测试采集 10 个 200 毫秒的样本，并报告耗时和内存分配。使用 `make bench BENCH=EventFD` 可只运行 eventfd 测试。

比较两个版本时，请在同一台机器上使用相同的内核和 Go 版本，分别保存输出，再运行 `benchstat before.txt after.txt`。`BenchmarkEventFD_SignalWait` 测量一次发送信号和一次等待的总耗时。定时器到期读取基准测试用 `retries/op` 表示每次成功读取所需的重试次数。

## 许可证

[MIT](LICENSE)

©2025 [Hayabusa Cloud Co., Ltd.](https://code.hybscloud.com)
