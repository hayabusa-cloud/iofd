# iofd

[![Go Reference](https://pkg.go.dev/badge/code.hybscloud.com/iofd.svg)](https://pkg.go.dev/code.hybscloud.com/iofd)
[![Benchmarks](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml/badge.svg)](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml)
[![Codecov](https://codecov.io/gh/hayabusa-cloud/iofd/graph/badge.svg)](https://codecov.io/gh/hayabusa-cloud/iofd)
[![License: MIT](https://img.shields.io/badge/License-MIT.svg)](LICENSE)

Linux、Darwin、FreeBSD でファイルディスクリプタを扱う Go パッケージです。

[English](README.md) | [简体中文](README.zh-CN.md) | [Español](README.es.md) | **日本語** | [Français](README.fr.md)

## 概要

`iofd` は、Unix のファイルディスクリプタとそのライフサイクルを管理する Go パッケージです。ファイルディスクリプタとは、プロセス内で開いているファイルやソケットなどのリソースを識別する番号です。

たとえば、イベントループでソケットへのデータの到着を監視するとします。監視中に所有者がディスクリプタを開いたままにしておくなら、イベントループは `PollFd` インターフェースの唯一のメソッド `Fd()` で番号を借りられます。元のディスクリプタを閉じた後も監視を続ける場合は、あらかじめ `FD.Dup` で作った複製をイベントループに渡します。複製は同じソケットを指し、イベントループ側で個別に閉じられます。

基本型の `FD` は、読み書きとフラグの変更にも対応しています。Linux では、イベントカウンタ、タイマー、プロセス、メモリ上のファイル、シグナルも共通の `Fd` と `Close` メソッドで扱えます。

## インストール

Go 1.27 以降を使用してください。

```sh
go get code.hybscloud.com/iofd
```

Linux では、モジュールのルートで `go test -timeout=120s -run '^Example' -v .` を実行すると[サンプル](example_linux_test.go)を試せます。

## FD の操作

`NewFD` は既存のディスクリプタ番号をラップします。開いている `FD` をコピーすると、両方の変数が同じ番号を保持します。片方で閉じた後にカーネルがその番号を再利用すると、もう片方で別のファイルを閉じてしまうおそれがあります。同じハンドルを共有するには `*iofd.FD` を渡します。個別に閉じるには `Dup` で[別のディスクリプタ](https://man7.org/linux/man-pages/man2/dup.2.html)を作成します。

この関数は、読み書き用（`O_RDWR`）に開いた一時ファイルのディスクリプタ `rawFd` を引き取り、関数を抜けるときに閉じます。ファイルの内容は `ab` で、次の読み取りはオフセット 0 から始まります。

```go
fd := iofd.NewFD(rawFd)
defer fd.Close()

dup, err := fd.Dup() // 別々に閉じられますが、ファイルオフセットは共有します。
if err != nil {
	return 0, err
}
defer dup.Close()

var buf [1]byte
n, err := fd.Read(buf[:]) // 'a' を読み取ると、共有オフセットが 1 に進みます。
if err != nil {
	return 0, err
}
return dup.Write(buf[:n]) // 'b' を上書きし、ファイルの内容は "aa" になります。
```

カーネルは現在のファイル位置（オフセット）を、`fd` と `dup` が共有するオープンファイル記述に記録します。`fd` で `a` を読むと、オフセットは 2 バイト目に進みます。そこで `dup` から `a` を書き込むと `b` が上書きされます。書き込みの戻り値は `(1, nil)` で、ファイルの内容は `aa` になります。

`rawFd` を借りる場合は `defer fd.Close()` を省きます。`Dup` の呼び出しも含め、`fd` を使い終えるまで元のディスクリプタを開いたままにし、`dup` だけを閉じます。詳しくは[ディスクリプタを閉じる責任](agents/close.md)を参照してください。

| 操作 | 効果 |
|-----------|------|
| `fd.Raw()` | ディスクリプタ番号（`int32`）を借用します。この番号を使う間は `fd` を開いたままにします。 |
| `fd.Valid()` | 保持しているディスクリプタ番号が 0 以上かどうかを返します。確認の直後に別の goroutine が `fd` を閉じることがあります。 |
| `fd.SetNonblock(true)` | `fd` とその複製で共有するノンブロッキングフラグ（`O_NONBLOCK`）を有効にします。 |
| `fd.SetCloexec(true)` | 新しいプログラムの実行時に閉じるフラグ（`FD_CLOEXEC`）を `fd` にだけ設定します。`Dup` は新しいディスクリプタにこのフラグを自動で設定します。 |

`Fd()` は借用する番号を `int` で返します。`Close` を呼ぶ前に、新しい操作の受け付けを停止し、借用した番号を含めてすべての利用が終わるのを待ちます。`Close` は番号をアトミックに `-1` に置き換えます。同じ変数に対する 2 回目以降の呼び出しは `nil` を返します。

### 入出力の結果

`FD.Read` と `FD.Write` はそれぞれ [`zcall`](https://pkg.go.dev/code.hybscloud.com/zcall) を通じて、1 回の操作につき最大 1 回のシステムコールを実行します。Go のスケジューラがシステムコールの前後に行う処理を省くため、ブロックすると他の goroutine の実行が遅れることがあります。

- ストリームへの書き込みは `n < len(p)` でも成功することがあります。残りの `p[n:]` から続けます。
- システムコールが失敗すると、バイト数 0 とエラーを返します。`EAGAIN` の場合、`iofd` は [`iox.ErrWouldBlock`](https://pkg.go.dev/code.hybscloud.com/iox#ErrWouldBlock) を返します。操作を保留し、ディスクリプタの準備が整ったら再試行します。`iofd.ErrClosed` はディスクリプタが閉じているか無効であることを示します。
- 空のスライスを渡すと、どちらのメソッドもディスクリプタを確認せずに `(0, nil)` を返します。空でないバッファへの読み取りが 0 バイトの場合は、ストリームの終端や空のデータグラムの可能性があります。

## Linux 固有のハンドル

### イベントカウンタ

作成直後の [`EventFD`](https://man7.org/linux/man-pages/man2/eventfd.2.html) はノンブロッキングです。カウンタが 0 なら `Wait` はすぐに `iox.ErrWouldBlock` を返します。イベントループでは読み取り可能になってから再試行します。ここでは同じ goroutine から `Signal` を呼びます。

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

`Signal` は指定した値をカウンタに加えます。`Wait` が成功すると、合計値を返し、カウンタを 0 に戻します。`NewEventFDSemaphore` を使うと、読み取りが成功するたびに `1` を返し、カウンタを 1 減らします。

### タイマー

`NewTimerFD` は単調増加クロックを使います。イベントループでは `timer.Fd()` が読み取り可能になるのを待ちます。この例ではタイマーを 1 回だけ発火するように設定し、`iox.Backoff` で間隔を空けながら読み取りを再試行します。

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

周期タイマーでは 1 回の読み取りで複数回の満了が報告されることがあります。[`ArmAt`](https://man7.org/linux/man-pages/man2/timerfd_create.2.html) には、タイマーのクロックを基準とする時刻をナノ秒単位で渡します。Unix 時刻を使う場合は `NewTimerFDRealtime` で作成します。

### 共有メモリ

`MemFD` はサイズを設定してからマッピングします。この例では、共有マッピングに書き込んだバイト列を、ファイルオフセットを動かさずに `Pread` で読み取ります。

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

`Unmap` を呼ぶ前に `MappedRegion.Bytes()` と `Ptr()` の戻り値を使い終えてください。上の `defer` はマッピングを解除してからファイルを閉じます。ディスクリプタを閉じるだけでは[マッピング](https://man7.org/linux/man-pages/man2/mmap.2.html)は残ります。

### プロセスとシグナル

`PidFD` は、後で PID が再利用されても元のプロセスを識別します。[`GetFD`](https://man7.org/linux/man-pages/man2/pidfd_getfd.2.html) が成功したら、呼び出し側が新しいディスクリプタを閉じます。

[`SignalFD`](https://www.man7.org/linux/man-pages/man2/signalfd.2.html) を使う前に、対象のシグナルを受信し得るすべてのスレッドでそのシグナルをブロックします。`SetMask` は監視するシグナルを変更します。他の `SetMask` や `Mask` の呼び出しと重ならないようにしてください。

### 作成時のフラグ

| コンストラクタ | 作成時のフラグ |
|----------------|------------------|
| `NewEventFD` | `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewEventFDSemaphore` | `EFD_SEMAPHORE`, `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewTimerFD`, `NewTimerFDRealtime`, `NewTimerFDBoottime` | `TFD_NONBLOCK`, `TFD_CLOEXEC` |
| `NewSignalFD` | `SFD_NONBLOCK`, `SFD_CLOEXEC` |
| `NewPidFD` | `PIDFD_NONBLOCK` |
| `NewPidFDBlocking` | `0` |
| `NewMemFD` | `MFD_CLOEXEC` |
| `NewMemFDSealed` | `MFD_CLOEXEC`, `MFD_ALLOW_SEALING` |
| `NewMemFDHugeTLB` | `MFD_CLOEXEC`, `MFD_HUGETLB` |

`pidfd_open` はフラグに `0` を渡しても `FD_CLOEXEC` を設定します。`memfd_create` にはノンブロッキング I/O を指定するフラグがありません。

## インターフェース

| インターフェース | メソッド |
|---|---|
| `PollFd` | `Fd` |
| `PollCloser` | `PollFd` + `Close` |
| `Reader` | `Read` |
| `Writer` | `Write` |
| `ReadWriter` | `Reader` + `Writer` |
| `Handle` | `PollCloser` + `ReadWriter` |
| `Signaler` | `PollCloser` + `Signal`, `Wait` |
| `Timer` | `PollCloser` + `Arm`, `Disarm` |

`EventFD`、`TimerFD`、`SignalFD` の固定長の操作は、成功時にヒープ上のメモリを確保しません。

## 対応プラットフォーム

| プラットフォーム | 基本型 `FD` | Linux 固有のハンドル |
|---|---|---|
| Linux/amd64, Linux/arm64 | 対応 | 対応 |
| Darwin/arm64, FreeBSD/amd64 | 対応 | 非対応 |

## ベンチマーク

Linux で `make bench` を実行すると、`-cpu=1` で各ベンチマークを 200 ミリ秒ずつ 10 回測定し、実行時間とメモリ割り当てを表示します。`make bench BENCH=EventFD` で eventfd の測定だけを実行できます。

リビジョンを比較するには、同じマシンでカーネルと Go のバージョンを揃え、それぞれの出力を保存して `benchstat before.txt after.txt` を実行します。`BenchmarkEventFD_SignalWait` はシグナルの送信と待機を 1 組として測定します。タイマーの満了回数を読むベンチマークでは、読み取りが完了するまでのリトライ回数を `retries/op` で示します。

## ライセンス

[MIT](LICENSE)

©2025 [Hayabusa Cloud Co., Ltd.](https://code.hybscloud.com)
