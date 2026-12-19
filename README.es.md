# iofd

[![Go Reference](https://pkg.go.dev/badge/code.hybscloud.com/iofd.svg)](https://pkg.go.dev/code.hybscloud.com/iofd)
[![Benchmarks](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml/badge.svg)](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml)
[![Codecov](https://codecov.io/gh/hayabusa-cloud/iofd/graph/badge.svg)](https://codecov.io/gh/hayabusa-cloud/iofd)
[![License: MIT](https://img.shields.io/badge/License-MIT.svg)](LICENSE)

Descriptores de archivo en Go para Linux, Darwin y FreeBSD.

[English](README.md) | [简体中文](README.zh-CN.md) | **Español** | [日本語](README.ja.md) | [Français](README.fr.md)

## Descripción general

`iofd` es un paquete de Go para gestionar los descriptores de archivo de Unix y su ciclo de vida. Un descriptor de archivo es un número que identifica un archivo abierto, un socket u otro recurso dentro de un proceso.

Por ejemplo, un bucle de eventos puede vigilar la llegada de datos a un socket. Mientras el propietario mantenga abierto el descriptor, el bucle puede tomar prestado su número mediante `Fd()`, el único método de la interfaz `PollFd`. Si el bucle debe seguir vigilando el socket una vez cerrado el descriptor original, pásale un duplicado creado con `FD.Dup`. El duplicado se refiere al mismo socket y el bucle puede cerrarlo por su cuenta.

El tipo `FD` también permite leer, escribir y modificar indicadores. En Linux, `iofd` ofrece los mismos métodos `Fd` y `Close` para contadores de eventos, temporizadores, procesos, archivos en memoria y señales.

## Instalación

Usa Go 1.27 o una versión posterior.

```sh
go get code.hybscloud.com/iofd
```

En Linux, ejecuta los [ejemplos](example_linux_test.go) con `go test -timeout=120s -run '^Example' -v .` desde la raíz del módulo.

## Operaciones con FD

`NewFD` encapsula un número de descriptor existente. Al copiar un `FD` abierto, se copia ese número. Si una copia cierra el descriptor y el kernel reutiliza el número, cerrar la otra copia puede cerrar un archivo ajeno. Pasa un `*iofd.FD` para compartir el mismo descriptor o llama a `Dup` para obtener un [segundo descriptor](https://man7.org/linux/man-pages/man2/dup.2.html).

Esta función se encarga de cerrar `rawFd`, el descriptor de un archivo temporal abierto para lectura y escritura (`O_RDWR`). El archivo contiene `ab` y la siguiente lectura comienza en la posición 0.

```go
fd := iofd.NewFD(rawFd)
defer fd.Close()

dup, err := fd.Dup() // Dos descriptores con una posición compartida.
if err != nil {
	return 0, err
}
defer dup.Close()

var buf [1]byte
n, err := fd.Read(buf[:]) // Lee 'a' y avanza la posición compartida a 1.
if err != nil {
	return 0, err
}
return dup.Write(buf[:n]) // Sobrescribe la 'b'. El archivo queda con "aa".
```

El kernel guarda la posición actual en una estructura llamada descripción de archivo abierto, que comparten `fd` y `dup`. Al leer `a` mediante `fd`, la posición avanza al segundo byte. Por eso, la escritura mediante `dup` sustituye `b` por `a`, devuelve `(1, nil)` y deja el archivo con el contenido `aa`.

Si recibes `rawFd` en préstamo, omite `defer fd.Close()`. Mantén el original abierto durante la llamada a `Dup` y hasta el último uso de `fd`. Cierra solo `dup`. Consulta [quién cierra el descriptor](agents/close.md).

| Operación | Efecto |
|-----------|------|
| `fd.Raw()` | Devuelve el número del descriptor en préstamo (`int32`). Mantén `fd` abierto mientras uses ese número. |
| `fd.Valid()` | Indica si el número de descriptor almacenado es mayor o igual que cero. Otra goroutine puede cerrar `fd` justo después de la comprobación. |
| `fd.SetNonblock(true)` | Activa el modo no bloqueante (`O_NONBLOCK`) para `fd` y sus duplicados. |
| `fd.SetCloexec(true)` | Activa el cierre al ejecutar un nuevo programa (`FD_CLOEXEC`) solo para `fd`. `Dup` activa este indicador automáticamente en el nuevo descriptor. |

`Fd()` devuelve el número prestado como un `int`. Antes de llamar a `Close`, impide que se inicien nuevas operaciones y espera a que terminen todas las que usen el descriptor o su número. `Close` sustituye el número por `-1` de forma atómica. Las llamadas posteriores sobre la misma variable devuelven `nil`.

### Resultados de E/S

`FD.Read` y `FD.Write` realizan como máximo una llamada al sistema por operación mediante [`zcall`](https://pkg.go.dev/code.hybscloud.com/zcall). Estas llamadas omiten los mecanismos del planificador de Go para llamadas al sistema, por lo que una llamada bloqueante puede retrasar a otras goroutines.

- Una escritura en un flujo puede completarse sin error con `n < len(p)`. Continúa con `p[n:]`.
- Si la llamada al sistema falla, el método devuelve cero bytes y un error. Para `EAGAIN`, `iofd` devuelve [`iox.ErrWouldBlock`](https://pkg.go.dev/code.hybscloud.com/iox#ErrWouldBlock). Conserva la operación pendiente y vuelve a intentarla cuando el descriptor esté listo. `iofd.ErrClosed` indica un descriptor cerrado o no válido.
- Con un slice vacío, ambos métodos devuelven `(0, nil)` sin comprobar el descriptor. Con un búfer no vacío, una lectura de cero bytes puede indicar el fin de un flujo o un datagrama vacío.

## Descriptores de Linux

### Contadores de eventos

Un [`EventFD`](https://man7.org/linux/man-pages/man2/eventfd.2.html) recién creado es no bloqueante. Si el contador está a cero, `Wait` devuelve `iox.ErrWouldBlock` de inmediato. En un bucle de eventos, vuelve a intentarlo cuando el descriptor esté listo para la lectura. Aquí la misma goroutine llama a `Signal`.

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

`Signal` suma su argumento al contador. Cuando `Wait` tiene éxito, devuelve el total y pone el contador a cero. Con `NewEventFDSemaphore`, cada lectura correcta devuelve `1` y resta una unidad.

### Temporizadores

`NewTimerFD` usa el reloj monotónico. En un bucle de eventos, vigila cuándo `timer.Fd()` está listo para la lectura. Este ejemplo independiente usa `iox.Backoff` para espaciar los reintentos hasta el único vencimiento del temporizador.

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

Una sola lectura puede indicar varios vencimientos de un temporizador periódico. [`ArmAt`](https://man7.org/linux/man-pages/man2/timerfd_create.2.html) recibe un instante en nanosegundos según el reloj del temporizador. Para marcas de tiempo Unix, usa `NewTimerFDRealtime`.

### Memoria compartida

Establece el tamaño del `MemFD` antes de mapearlo en memoria. Aquí `Pread` lee los bytes escritos a través del mapeo compartido sin cambiar la posición en el archivo.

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

Termina de usar los valores devueltos por `MappedRegion.Bytes()` y `Ptr()` antes de llamar a `Unmap`. Las dos llamadas diferidas con `defer` liberan primero el mapeo y luego cierran el archivo. Cerrar solo el descriptor mantiene el [mapeo](https://man7.org/linux/man-pages/man2/mmap.2.html) en memoria.

### Procesos y señales

Un `PidFD` identifica un proceso concreto aunque el kernel reutilice su PID más adelante. Si [`GetFD`](https://man7.org/linux/man-pages/man2/pidfd_getfd.2.html) tiene éxito, quien lo llama debe cerrar el nuevo descriptor.

Antes de usar [`SignalFD`](https://www.man7.org/linux/man-pages/man2/signalfd.2.html), bloquea las señales seleccionadas en los hilos que puedan recibirlas. `SetMask` cambia las señales que vigila el descriptor. Serializa esta llamada con las demás llamadas a `SetMask` y `Mask`.

### Indicadores de creación

| Constructor | Indicadores de creación |
|-------------|-----------------------|
| `NewEventFD` | `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewEventFDSemaphore` | `EFD_SEMAPHORE`, `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewTimerFD`, `NewTimerFDRealtime`, `NewTimerFDBoottime` | `TFD_NONBLOCK`, `TFD_CLOEXEC` |
| `NewSignalFD` | `SFD_NONBLOCK`, `SFD_CLOEXEC` |
| `NewPidFD` | `PIDFD_NONBLOCK` |
| `NewPidFDBlocking` | `0` |
| `NewMemFD` | `MFD_CLOEXEC` |
| `NewMemFDSealed` | `MFD_CLOEXEC`, `MFD_ALLOW_SEALING` |
| `NewMemFDHugeTLB` | `MFD_CLOEXEC`, `MFD_HUGETLB` |

`pidfd_open` activa `FD_CLOEXEC` incluso cuando el argumento de indicadores vale `0`. `memfd_create` carece de un indicador de creación para la E/S no bloqueante.

## Interfaces

| Interfaz | Métodos |
|---|---|
| `PollFd` | `Fd` |
| `PollCloser` | `PollFd` + `Close` |
| `Reader` | `Read` |
| `Writer` | `Write` |
| `ReadWriter` | `Reader` + `Writer` |
| `Handle` | `PollCloser` + `ReadWriter` |
| `Signaler` | `PollCloser` + `Signal`, `Wait` |
| `Timer` | `PollCloser` + `Arm`, `Disarm` |

Las operaciones de tamaño fijo sobre `EventFD`, `TimerFD` y `SignalFD` que terminan sin error no reservan memoria en el heap.

## Plataformas compatibles

| Plataforma | Tipo `FD` | Descriptores de Linux |
|---|---|---|
| Linux/amd64, Linux/arm64 | Sí | Sí |
| Darwin/arm64, FreeBSD/amd64 | Sí | No |

## Pruebas de rendimiento

En Linux, `make bench` toma diez muestras de 200 ms por benchmark con `-cpu=1` e informa del tiempo y las asignaciones de memoria. Usa `make bench BENCH=EventFD` para ejecutar solo los benchmarks de eventfd.

Para comparar dos revisiones, guarda la salida de cada una en la misma máquina, con las mismas versiones del kernel y de Go, y ejecuta `benchstat before.txt after.txt`. `BenchmarkEventFD_SignalWait` mide el tiempo conjunto de enviar una señal y esperar a recibirla. Los benchmarks de expiración del temporizador indican en `retries/op` cuántos reintentos requiere cada lectura completada.

## Licencia

[MIT](LICENSE)

©2025 [Hayabusa Cloud Co., Ltd.](https://code.hybscloud.com)
