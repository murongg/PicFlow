# AGENTS.md

PicFlow is a native Go desktop image uploader built with MyGo. macOS is the
primary runtime verification target. Windows and Linux use the shared UI and
platform-specific desktop integrations.

## Setup and validation

- Use the Go and MyGo versions declared in `go.mod`.
- Run `CGO_ENABLED=0 go test -count=1 ./...` and `CGO_ENABLED=0 go vet ./...`
  for Go changes. Use `gofmt` on the Go files you edit.
- Read [the design system](DESIGN.md) for UI changes. Check the minimum and
  default window sizes, light and dark themes, and long translations. Verify
  keyboard access and layout at the tray's 330-point width.
- Read [the operations guide](PRODUCTION.md) for local builds, packaging, and
  releases. Use `actionlint` to validate workflow changes.

## Code conventions

- Reuse MyGo controls and the existing upload flow in `jobs.go` and `queue.go`.
  Keep host-specific behavior in `provider.go` and the relevant adapters.
  Isolate OS-specific code with Go platform files or build constraints.
- Keep network and image processing work off the UI thread. Apply the results
  to application state on the main thread with `mygo.RunOnMain`.
- Preserve compatibility with existing `library.json` files and queued tasks.
  Cover partial failures and retries when changing persistence. Store host
  credentials through `mygo.Secrets` and keep them out of logs and fixtures.
- Add a short comment where an invariant or ordering requirement would be
  easy to miss in a later edit.

## Testing and changes

- Start behavior changes with a failing test. Prefer the Superpowers TDD skill
  when available, otherwise use `tdd`. Use synthetic fixtures, temp directories,
  and local mock services. Verify runtime configuration with the relevant build
  or integration command. Check text-only edits for accuracy and formatting.
- Verify the intended result before reporting completion. Prefer the
  Superpowers verification skill when available, otherwise use `verify`.
  Identify the platforms on which you actually ran the app.
- Keep routine changes small. Save specs or plans under `docs/specs/` or
  `docs/plans/` when needed. Commit those working notes only on request.
- Preserve existing changes in the checkout. Follow the user's scope for Git
  operations and releases. Apply the relevant Git skill when changing
  branches, writing commit messages, or preparing pull requests.
