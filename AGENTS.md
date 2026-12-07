# AGENTS.md

Guidelines for AI coding agents working in this Go repository.
Follow these rules strictly. When in doubt, match existing codebase conventions.

## 1. Project Context & Toolchain

- **Language:** Go `[1.23+]` (check `go.mod` before using newer stdlib features like `slog`, `slices`, `maps`, `iter`, `min/max`).
- **Build Target:** `[CGO_ENABLED=0]` static binary unless CGO is explicitly required by a package.
- **Core Stack:** `[e.g., Gin / Chi, GORM / sqlx, Zap / slog, Cobra + Viper, SQLite / PostgreSQL]`
- **Communication:** Respond to the user in Chinese; keep code identifiers, error messages, and exported GoDoc comments in concise English (unless the repo already uses Chinese comments).

## 2. Verification Commands (Mandatory Before Finishing)

After modifying code, you MUST run the relevant checks and fix all failures before reporting completion:

```bash
# Format & static analysis
gofmt -s -w .
go vet ./...

# Unit & race tests (always include -race for concurrent code)
go test -race -count=1 ./...

# Linter (if installed in environment)
golangci-lint run ./...

# Build verification
CGO_ENABLED=0 go build ./...
```

- Never claim tests pass without actually running them.
- Never delete, skip (`t.Skip`), or weaken existing tests just to make a build pass.

## 3. Architecture & Package Layout

- `cmd/<app>/`: Entrypoints (`main.go`) only. Keep thin—wire config, dependencies, and lifecycle here; no business logic.
- `internal/`: Private application code. Enforce unidirectional dependencies:
  `handler/transport -> service/usecase -> repository/store`
- `pkg/`: Reusable libraries with stable APIs (only if intended for external import).
- **No circular dependencies.** Never import `handler` from `service`, or `service` from `repository`.
- **No package-level mutable state.** Inject dependencies explicitly via constructors (`NewXxx(...) *Xxx`) rather than relying on global singletons or `init()` side effects.

## 4. Go Coding Standards

### Error Handling
- Always check every returned `error`. Never silently discard errors with `_` unless explicitly documented why it is safe.
- Wrap errors with context using `fmt.Errorf("action description: %w", err)` so callers can inspect via `errors.Is` / `errors.As`.
- Handle errors once: either **log it** OR **return it**, never both at the same layer (prevents duplicate log noise).
- Error strings must be lowercase and must not end with punctuation (e.g., `"failed to load config"`, not `"Failed to load config."`).
- **Never `panic`** in business logic, handlers, or library code. Reserve `panic` strictly for unrecoverable startup misconfiguration in `main` or `Must*` helpers.

### Context & Concurrency
- Pass `context.Context` as the **first parameter** (`ctx context.Context`) of any function doing I/O, RPC, DB queries, or blocking waits.
- **Never store `context.Context` inside a struct.**
- Every goroutine MUST have a clear shutdown/exit path (use `ctx.Done()`, `sync.WaitGroup`, or `golang.org/x/sync/errgroup`). Never spawn untracked fire-and-forget goroutines.
- Guard all shared mutable state with `sync.Mutex` / `sync.RWMutex` / `sync/atomic` or channels. Always defer `mu.Unlock()` immediately after `mu.Lock()`.
- Avoid copying values containing `sync.Mutex`, `sync.WaitGroup`, or other non-copyable types.

### Interfaces & Types
- **Accept interfaces, return concrete structs.**
- Define interfaces on the **consumer side**, not the implementation side. Keep interfaces small (1–3 methods).
- Prefer zero-value-useful structs. Preallocate slices/maps when capacity is known (`make([]T, 0, n)`).
- Use `any` instead of `interface{}`.

### Resource Management & I/O
- `defer` resource cleanup (`Close()`, `Unlock()`, `Cancel()`) immediately after checking the creation error.
- For `net/http` clients: always set explicit timeouts (never use `http.DefaultClient` in production), always `defer resp.Body.Close()`, and drain unread bodies when reusing connections.
- Use `io.LimitReader` when reading untrusted HTTP bodies or external streams to prevent OOM.

### Logging & Observability
- Use the project's structured logger (`log/slog` or `zap`). Never use `fmt.Println` or standard `log.Print` in production code.
- Never log secrets, API keys, tokens, passwords, or full raw PII.

## 5. Testing Guidelines

- Write **table-driven tests** (`tests := []struct{ name string; ... }`) with `t.Run(tc.name, ...)` for functions with multiple cases.
- Mark test helpers with `t.Helper()`.
- Use `t.TempDir()` for filesystem tests and `httptest.NewServer` for HTTP client tests; clean up with `t.Cleanup`.
- Avoid `time.Sleep` for synchronization in tests—use channels, `WaitGroup`, or deterministic clocks/polling with deadlines.
- Test behavior and edge cases (nil inputs, empty slices, context cancellation, error paths), not internal private implementation details.

## 6. Dependencies & Security

- Prefer the Go standard library before adding third-party dependencies.
- Never introduce a new dependency in `go.mod` without clear justification; run `go mod tidy` after any dependency change.
- Always use parameterized SQL queries (`?` / `$1`); never concatenate user input into SQL strings or shell commands.
- Validate all external inputs at the boundary (`handler` / CLI flags / config loader).

## 7. File Editing Rules (Strict)
- Always read the target file range immediately before calling the `edit` tool to ensure exact whitespace, indentation, and line matching.
- Include 3–5 lines of unique surrounding context in every `edit` patch, and keep each edit small and focused.
- NEVER use Python, Perl, sed, or shell scripts in the terminal to modify source code files. If an `edit` call fails, re-read the file first and retry with accurate context (or use full-file write for small files).

## 8. Agent Workflow & Guardrails

- **Read before editing:** Inspect the target file and its callers/tests before proposing changes.
- **Minimal, focused diffs:** Only modify code directly related to the task. Do not opportunistically reformat or refactor unrelated files.
- **Keep functions cohesive:** If a change makes a function overly nested, use early returns (guard clauses) to keep the happy path left-aligned.
- **Ambiguity:** If requirements conflict with existing architecture or require breaking API/DB schema changes, stop and explain the trade-offs before editing.