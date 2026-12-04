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
| A compact syntax with a 15-keyword core | The lexer recognizes the core words. The compiler currently supports functions, `extern`, structs, `if`/`else`, `for`, `return`, and the `and`, `or`, and `not` operators. `enum`, `is`, and several other tokens are not implemented as language constructs yet. |
| Copy-on-write value semantics without GC or lifetime annotations | Not implemented. Structs are currently heap allocated; runtime retain/release functions are placeholders. Do not assume automatic reclamation or independent value semantics. |
| Lightweight M:N concurrency using `spawn` | Not implemented. The runtime's `neri_spawn` currently invokes its callback synchronously; it does not schedule fibers across worker threads. |
| Explicit `Result<T, E>` errors and matching with `is` | Not implemented. Enums, `Result`, and exhaustive matching are not currently supported. |
| Direct C ABI calls through `extern` | Implemented for external function declarations and native linking. |
| Small, inspectable QBE backend | The compiler emits QBE SSA and uses QBE plus `cc` to build native executables. Fast compile times are a goal, not a measured guarantee yet. |

The lexer also recognizes `true` and `false` as boolean literals. Being
recognized by the lexer does not necessarily mean a token is supported in every
parser or runtime context.

## Current language support

The compiler supports `int`, `bool`, and `str`; typed function arguments and
returns; external declarations; `if`/`else`; conditional and unconditional
`for` loops; short-circuit `and`/`or`; unary `not`; arithmetic and compound
integer assignment; and named structs with field reads and writes. Structs are
currently represented by allocated pointers.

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
To try it locally, open that folder in VS Code and press `F5` to launch an
Extension Development Host, then open a `.nr` file in that window.
