# iofd

Use `code.hybscloud.com/iofd` with Go 1.27 or later to manage [file descriptors](README.md#fd-operations) and [Linux handles](README.md#linux-handles).

- Decide [who closes the descriptor](agents/close.md) before passing it on. Pass a `*iofd.FD` to share the handle. Use `Dup` when the recipient needs to close its own descriptor.
- Keep the descriptor open while anyone uses a number from `Fd` or `Raw`. Stop new work and finish outstanding uses before `Close`.
- On `iox.ErrWouldBlock`, keep the pending work and retry on readiness. For a short stream write, keep only the unwritten suffix.

On Linux, run `go test -timeout=120s -run '^Example' -v .` from the module root. The [examples](example_linux_test.go) cover duplication, signaling, timers and shared memory. [Contributor guidance](.github/instructions/copilot.instructions.md)
