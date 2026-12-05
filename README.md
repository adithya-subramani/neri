# Neri
Neri is an experiment in a statically typed, compiled systems language. Its
design aims for a small, readable syntax, native C interoperability, and safer
value semantics and concurrency without a tracing garbage collector or
user-written lifetimes. The Go compiler is in [`neric/`](./neric).

**Neri is an early prototype.** The design goals below are not all implemented;
the status section describes what the compiler and runtime do today.

## Design goals and status

| Goal | Status |
| --- | --- |
| A compact syntax with a 15-keyword core | The compiler supports functions, `extern`, structs, concrete enums, `is` patterns, `if`/`else`, `for`, `return`, `spawn`, and the `and`, `or`, and `not` operators. |
| Copy-on-write value semantics without GC or lifetime annotations | Implemented for heap-backed structs. Refcounts are atomic; field mutation detaches shared root structs. Nested struct fields are currently inline values. |
| Lightweight M:N concurrency using `spawn` | Initial runtime support uses a bounded pthread worker pool and `ucontext` run-to-completion fibers. Spawned work is joined during process shutdown. There is no yield, cancellation, or task handle yet. |
| Explicit `Result<T, E>` errors and matching with `is` | Concrete enums with zero or one payload and `is` branch bindings are implemented. Generic `Result<T, E>` is not supported yet. Exhaustive chains participate in return checking. |
| Direct C ABI calls through `extern` | Implemented for external function declarations and native linking. |
| Small, inspectable QBE backend | The compiler emits QBE SSA and uses QBE plus `cc` to build native executables. Fast compile times are a goal, not a measured guarantee yet. |

The lexer also recognizes `true` and `false` as boolean literals. Being
recognized by the lexer does not necessarily mean a token is supported in every
parser or runtime context.

## Long-term goals and anti-goals

The design keeps achievable features in scope while separating v1 commitments
from longer-term research. Goals such as fast generic compilation, static
analysis to reduce CoW refcount operations, preventing blocking C calls from
starving fiber workers, compile-time execution, and cycle-free reference
counting remain possible future work, not v1 requirements.

Neri does not promise guarantees that conflict with general computation or
unconstrained native interop:

- No universal compile-time proof that arbitrary programs terminate, avoid
  running out of memory, or never index out of bounds. The compiler can prove
  such properties in restricted cases; runtime checks and explicit constraints
  are appropriate where static proof is unavailable.
- No combination of unrestricted shared mutation, data-race freedom, and zero
  synchronization cost. Shared mutation requires a discipline or synchronization.
- No runtime reflection of erased values without retaining or generating
  metadata.
- No zero-copy interpretation of arbitrary serialized bytes as native values
  without validation or a constrained wire-compatible representation.
- No whole-program memory-safety guarantee across arbitrary unchecked C
  pointers or inline assembly. C interop remains available, but unsafe native
  operations are outside the language's safety guarantees.

## Current language support

The compiler supports `int`, `bool`, and `str`; typed function arguments and
returns; external declarations; `if`/`else`; conditional and unconditional
`for` loops; short-circuit `and`/`or`; unary `not`; arithmetic and compound
integer assignment; named structs; concrete enums with zero or one payload per
variant; and branch-scoped payload bindings using `is`. Struct values use
copy-on-write heap storage. Enum values use stack-backed tagged storage and a
hidden output buffer when returned from functions.

`spawn` accepts a call to a zero-result function. Primitive, string, and struct
arguments are captured by value; enum arguments and variadic tasks are not
supported. Fibers run to completion on up to four OS workers, and the runtime
waits for outstanding work at process exit.

For example:

```neri
extern fn printf(fmt: str, ...) -> int

pub fn main() -> int {
	answer := 42
	printf("Neri says %d\n", answer)
	return 0
}
```

## Compiler commands

Run commands from the `neric` directory:

```sh
go run . check ../dummy.nr
go run . emit-ssa ../dummy.nr
go run . build ../dummy.nr -o ./dummy
go run . run ../dummy.nr
go test ./...
```

`check` parses and semantically checks a source file. `emit-ssa` prints the
generated QBE SSA. `build` and `run` require QBE and a C compiler (`cc`); native
builds include the bundled runtime shim. The Go tests also exercise programs
under `neric/testdata`; each `.expected` file starts with `exit: <code>` followed
by the expected output.

## VS Code

The source extension in [`editors/vscode-neri/`](./editors/vscode-neri) provides
`.nr` syntax highlighting, comment toggling, bracket matching, and indentation.
To try it locally, open the repository in VS Code and press `F5`, then open a
`.nr` file in the Extension Development Host window.
