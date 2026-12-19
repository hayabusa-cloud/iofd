# Who closes the descriptor?

`NewFD(raw)` wraps an existing number. Decide who owns it before passing it on. Once a descriptor closes, the kernel can reuse its number for an unrelated file.

| What the recipient needs | What to pass | Who calls `Close` |
|---|---|---|
| Readiness notifications | A `PollFd` or its borrowed `Fd()` | The owner, after the poller stops using the number |
| I/O during the owner's lifetime | A pointer to the handle | The owner, after the last operation finishes |
| I/O after the original closes | The descriptor returned by `Dup()` | Each owner closes its own descriptor |

A queued retry still needs the descriptor. Before closing, stop accepting work, withdraw pending retries and wait for any operations already using the number. A `Valid` check cannot keep it open.

In the [duplication example](../example_linux_test.go), the file owns the original descriptor. Try calling `dup.Close()` immediately after the write. The original stays open, and `Pread` still reads `aa` because the two descriptors [shared the offset](../README.md#fd-operations).
