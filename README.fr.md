# iofd

[![Go Reference](https://pkg.go.dev/badge/code.hybscloud.com/iofd.svg)](https://pkg.go.dev/code.hybscloud.com/iofd)
[![Benchmarks](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml/badge.svg)](https://github.com/hayabusa-cloud/iofd/actions/workflows/benchmarks.yml)
[![Codecov](https://codecov.io/gh/hayabusa-cloud/iofd/graph/badge.svg)](https://codecov.io/gh/hayabusa-cloud/iofd)
[![License: MIT](https://img.shields.io/badge/License-MIT.svg)](LICENSE)

Descripteurs de fichiers en Go sous Linux, Darwin et FreeBSD.

[English](README.md) | [简体中文](README.zh-CN.md) | [Español](README.es.md) | [日本語](README.ja.md) | **Français**

## Présentation

`iofd` est un paquet Go qui gère les descripteurs de fichiers Unix et leur durée de vie. Un descripteur de fichier est un numéro qui identifie un fichier ouvert, un socket ou une autre ressource au sein d’un processus.

Prenons le cas d’une boucle d’événements qui surveille l’arrivée de données sur un socket. Tant que le propriétaire garde le descripteur ouvert, la boucle peut en emprunter le numéro en appelant `Fd()`, l’unique méthode de l’interface `PollFd`. Si la surveillance doit se poursuivre après la fermeture du descripteur d’origine, confiez à la boucle un duplicata créé avec `FD.Dup`. Il désigne le même socket et la boucle peut le fermer indépendamment de l’original.

Le type `FD` permet aussi de lire, d’écrire et de modifier les drapeaux. Sous Linux, `iofd` propose les mêmes méthodes `Fd` et `Close` pour les compteurs d’événements, les temporisateurs, les processus, les fichiers en mémoire et les signaux.

## Installation

Utilisez Go 1.27 ou une version ultérieure.

```sh
go get code.hybscloud.com/iofd
```

Sous Linux, exécutez les [exemples](example_linux_test.go) avec `go test -timeout=120s -run '^Example' -v .` depuis la racine du module.

## Opérations sur FD

`NewFD` encapsule un numéro de descripteur existant. Copier un `FD` ouvert copie ce numéro. Si une copie ferme le descripteur et que le noyau réattribue son numéro, la fermeture de l’autre copie risque de fermer un autre fichier. Passez un `*iofd.FD` pour partager le même descripteur ou appelez `Dup` pour obtenir un [second descripteur](https://man7.org/linux/man-pages/man2/dup.2.html).

Cette fonction prend en charge la fermeture de `rawFd`, le descripteur d’un fichier temporaire ouvert en lecture et en écriture (`O_RDWR`). Le fichier contient `ab` et la prochaine lecture commence à la position 0.

```go
fd := iofd.NewFD(rawFd)
defer fd.Close()

dup, err := fd.Dup() // Deux descripteurs, une même position dans le fichier.
if err != nil {
	return 0, err
}
defer dup.Close()

var buf [1]byte
n, err := fd.Read(buf[:]) // Lit 'a' et fait passer la position commune à 1.
if err != nil {
	return 0, err
}
return dup.Write(buf[:n]) // Écrase le 'b'. Le fichier contient alors "aa".
```

Le noyau conserve la position courante dans une structure appelée description de fichier ouvert, commune à `fd` et `dup`. La lecture de `a` via `fd` fait avancer cette position jusqu’au deuxième octet. L’écriture via `dup` remplace donc `b` par `a`, renvoie `(1, nil)` et laisse `aa` dans le fichier.

Si vous empruntez `rawFd`, omettez `defer fd.Close()`. L’original doit rester ouvert pendant `Dup` et jusqu’à la dernière utilisation de `fd`. Fermez uniquement `dup`. Voir [qui ferme le descripteur](agents/close.md).

| Opération | Effet |
|-----------|------|
| `fd.Raw()` | Renvoie le numéro emprunté du descripteur (`int32`). Gardez `fd` ouvert tant que vous utilisez ce numéro. |
| `fd.Valid()` | Indique si le numéro de descripteur stocké est positif ou nul. Une autre goroutine peut fermer `fd` juste après cet appel. |
| `fd.SetNonblock(true)` | Active le mode non bloquant (`O_NONBLOCK`) pour `fd` et ses duplicatas. |
| `fd.SetCloexec(true)` | Active la fermeture à l’exécution d’un nouveau programme (`FD_CLOEXEC`) pour `fd` seul. `Dup` active automatiquement ce drapeau sur le nouveau descripteur. |

`Fd()` renvoie le numéro emprunté sous la forme d’un `int`. Avant d’appeler `Close`, empêchez le démarrage de nouvelles opérations et attendez la fin de toutes les utilisations, y compris celles du numéro emprunté. `Close` remplace le numéro par `-1` de façon atomique. Les appels suivants sur la même variable renvoient `nil`.

### Résultats des entrées et sorties

`FD.Read` et `FD.Write` effectuent chacun au plus un appel système via [`zcall`](https://pkg.go.dev/code.hybscloud.com/zcall). Ces appels contournent les mécanismes de l’ordonnanceur Go prévus pour les appels système. Un appel bloquant peut donc retarder d’autres goroutines.

- Une écriture sur un flux peut réussir avec `n < len(p)`. Poursuivez avec `p[n:]`.
- En cas d’échec de l’appel système, la méthode renvoie zéro octet et une erreur. Pour `EAGAIN`, `iofd` renvoie [`iox.ErrWouldBlock`](https://pkg.go.dev/code.hybscloud.com/iox#ErrWouldBlock). Gardez l’opération en attente et réessayez dès que le descripteur est prêt. `iofd.ErrClosed` indique un descripteur fermé ou invalide.
- Avec une tranche vide, les deux méthodes renvoient `(0, nil)` sans vérifier le descripteur. Avec un tampon non vide, une lecture de zéro octet peut indiquer la fin d’un flux ou un datagramme vide.

## Descripteurs Linux

### Compteurs d’événements

Un nouvel [`EventFD`](https://man7.org/linux/man-pages/man2/eventfd.2.html) est non bloquant. Si le compteur est à zéro, `Wait` renvoie immédiatement `iox.ErrWouldBlock`. Dans une boucle d’événements, réessayez lorsque le descripteur est prêt en lecture. Ici, la même goroutine appelle `Signal`.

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

`Signal` ajoute sa valeur au compteur. En cas de succès, `Wait` renvoie le total et remet le compteur à zéro. Avec `NewEventFDSemaphore`, chaque lecture réussie renvoie `1` et décrémente le compteur d’une unité.

### Temporisateurs

`NewTimerFD` utilise l’horloge monotone. Dans une boucle d’événements, surveillez `timer.Fd()` en lecture. Cet exemple autonome utilise `iox.Backoff` pour espacer les tentatives jusqu’à l’unique expiration du temporisateur.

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

Une seule lecture peut signaler plusieurs expirations d’un temporisateur périodique. [`ArmAt`](https://man7.org/linux/man-pages/man2/timerfd_create.2.html) prend un instant en nanosecondes selon l’horloge du temporisateur. Pour les horodatages Unix, utilisez `NewTimerFDRealtime`.

### Mémoire partagée

Définissez la taille du `MemFD` avant de le projeter en mémoire. Ici, `Pread` lit les octets écrits via la projection partagée sans déplacer la position dans le fichier.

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

Terminez toute utilisation des valeurs renvoyées par `MappedRegion.Bytes()` et `Ptr()` avant d’appeler `Unmap`. Les deux appels différés avec `defer` libèrent la projection puis ferment le fichier. La fermeture du descripteur seul laisse la [projection](https://man7.org/linux/man-pages/man2/mmap.2.html) en place.

### Processus et signaux

Un `PidFD` désigne toujours le même processus, même si le noyau réattribue son PID par la suite. Si [`GetFD`](https://man7.org/linux/man-pages/man2/pidfd_getfd.2.html) réussit, l’appelant doit fermer le nouveau descripteur.

Avant d’utiliser [`SignalFD`](https://www.man7.org/linux/man-pages/man2/signalfd.2.html), bloquez les signaux choisis sur les threads susceptibles de les recevoir. `SetMask` modifie les signaux surveillés par le descripteur. Sérialisez cet appel avec les autres appels à `SetMask` et à `Mask`.

### Drapeaux de création

| Constructeur | Drapeaux de création |
|--------------|---------------------|
| `NewEventFD` | `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewEventFDSemaphore` | `EFD_SEMAPHORE`, `EFD_NONBLOCK`, `EFD_CLOEXEC` |
| `NewTimerFD`, `NewTimerFDRealtime`, `NewTimerFDBoottime` | `TFD_NONBLOCK`, `TFD_CLOEXEC` |
| `NewSignalFD` | `SFD_NONBLOCK`, `SFD_CLOEXEC` |
| `NewPidFD` | `PIDFD_NONBLOCK` |
| `NewPidFDBlocking` | `0` |
| `NewMemFD` | `MFD_CLOEXEC` |
| `NewMemFDSealed` | `MFD_CLOEXEC`, `MFD_ALLOW_SEALING` |
| `NewMemFDHugeTLB` | `MFD_CLOEXEC`, `MFD_HUGETLB` |

`pidfd_open` active `FD_CLOEXEC` même lorsque les drapeaux de création valent `0`. `memfd_create` ne propose aucun drapeau pour les E/S non bloquantes.

## Interfaces

| Interface | Méthodes |
|---|---|
| `PollFd` | `Fd` |
| `PollCloser` | `PollFd` + `Close` |
| `Reader` | `Read` |
| `Writer` | `Write` |
| `ReadWriter` | `Reader` + `Writer` |
| `Handle` | `PollCloser` + `ReadWriter` |
| `Signaler` | `PollCloser` + `Signal`, `Wait` |
| `Timer` | `PollCloser` + `Arm`, `Disarm` |

Les opérations de taille fixe sur `EventFD`, `TimerFD` et `SignalFD` ne font aucune allocation sur le tas en cas de succès.

## Plateformes prises en charge

| Plateforme | Type `FD` | Descripteurs Linux |
|---|---|---|
| Linux/amd64, Linux/arm64 | Oui | Oui |
| Darwin/arm64, FreeBSD/amd64 | Oui | Non |

## Mesures de performance

Sous Linux, `make bench` mesure chaque benchmark dix fois pendant 200 ms avec `-cpu=1` et indique le temps et les allocations mémoire. Utilisez `make bench BENCH=EventFD` pour sélectionner les benchmarks d’eventfd.

Pour comparer deux révisions, enregistrez leurs résultats sur la même machine, avec les mêmes versions du noyau et de Go, puis lancez `benchstat before.txt after.txt`. `BenchmarkEventFD_SignalWait` mesure le temps cumulé de l’envoi d’un signal et de son attente. Pour les lectures d’expirations du temporisateur, `retries/op` indique le nombre de nouvelles tentatives par lecture aboutie.

## Licence

[MIT](LICENSE)

©2025 [Hayabusa Cloud Co., Ltd.](https://code.hybscloud.com)
