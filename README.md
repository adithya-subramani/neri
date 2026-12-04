# Neri

Neri is a small compiled language with a Go-based compiler in [`neric/`](./neric).

## Compiler commands

Run commands from the `neric` directory:

```sh
go run . check ../dummy.nr
go run . emit-ssa ../dummy.nr
go run . build ../dummy.nr -o ./dummy
go run . run ../dummy.nr
```

`build` requires QBE and a C compiler (`cc`). Native builds include the bundled
runtime shim. `go test ./...` runs the compiler tests and the programs under
`neric/testdata`; each `.nr` file has a corresponding `.expected` file whose
first line is `exit: <code>` and whose remaining content is expected output.

## Current language support

The compiler supports `int`, `bool`, and `str`, typed function arguments and
returns, `if`/`else`, conditional and unconditional `for` loops, short-circuit
`and`/`or`, unary `not`, compound integer assignment, and named structs with
field reads and writes. Struct values are represented by pointers and allocated
through `neri_alloc`.

The runtime's retain/release functions are placeholders, and `neri_spawn` runs
its callback synchronously. Copy-on-write memory semantics and scheduled
M:N fibers are not implemented yet.
