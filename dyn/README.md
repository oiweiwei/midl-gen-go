# dyn: IDL at run time

`dyn` speaks RPC interfaces from raw IDL, without generated code. It is made of two layers:

* **`go-msrpc/ndr/reflect`**, the runtime. `TypeDesc` describes a type on the wire as plain data;
  `Struct` and `Union` are descriptor-backed values; `WriteValue` / `ReadValue` are the exported
  engine; `OperationDesc` and `Call` (an `ndr.Operation`) are operations. It knows nothing of IDL.
* **`dyn/ndrdesc`** (this nested module), the builder. `Builder.Describe` and
  `Builder.DescribeOperation` turn what the registry of `desc` knows of an IDL type or operation
  into `TypeDesc` / `OperationDesc`: alignment, trailing gap and pad (from `desc/ndr`), arrays and
  their `size_is` / `length_is` expressions, pointer kinds, enumerations, unions and switches.

## Values

A dynamic value is a Go primitive (`char` is `uint8`, `wchar_t` is `uint16`, an enumeration is the
`uint16` / `uint32` it is written as), a `string`, a `*ndr/reflect.Struct` (members in the order of the
wire, `Get` / `Set` / `Field` / `SetField` check the type), `[]any` for an array, a `*Union` (the
discriminant and the value of the arm), and for a pointer the value of its referent, `nil` being the
null pointer.

The `map[string]any` form is sugar on top (`ndr/reflect`: `Coerce`, `FromMap`, `(*Struct).ToMap`, `Plain`):
any Go number becomes the primitive of the kind (range-checked; a whole float is accepted, as JSON gives
it), a map a struct, a slice an array, `{"switch": sw, "value": arm}` a union. A document decoded from
JSON goes on the wire and back.

## What is supported

Primitives; fixed arrays; structs (nested, recursive); unique, `[ref]` and `[ptr]` pointers
(full pointers alias on read); strings behind a pointer, and fixed `[string]` arrays; conformant arrays and conformant varying
arrays (`size_is`, `length_is`), behind a pointer or ending a struct; conformant structs; enumerations;
unions (encapsulated or with `switch_is`); operations (request and response, `[ref]` parameters); COM
operations (the registry adds the `ORPCTHIS` / `ORPCTHAT` parameters, which are ordinary structs, extension
arrays with expression-valued `size_is` included; needs `dcom.idl`).

Everything else is an `UnsupportedError` that says what and where, never a silent mis-marshal. Not
yet: pipes, multi-dimensional arrays, `ms_union`, union arms of several members, arrays of
conformant arrays, `first_is` / `last_is`.

Fixed `[string]` arrays are supported: a varying string (offset, count with the terminator, the
characters), wherever the array is in the struct (C706 "Varying Strings"; the same in Samba's pidl).

A fixed array with `length_is` is a varying array (offset, count, then that many elements, the count cut at
the size), wherever it is in the struct. This is what Microsoft's MIDL does (its type format string for
such a member is `FC_SMVARRAY`, a varying array correlated to the length member, and `FC_WSTRING` /
`FC_CSTRING` for a fixed `[string]`), what C706 describes, and what the generator does since the change that
made it so. `first_is` / `last_is` on a fixed array are not done, in the generator either.

## How it is tested

The differential tests (`go test ./...` here) describe the same value twice, as a generated static type
(`internal/gen`, from `testdata/*.idl` by `go generate`) and as a dynamic one, and compare the bytes both
ways: the dynamic engine must write what generated code writes, and generated code must read it (and the
reverse). Every construct has a case; the runtime has unit tests of its own in `go-msrpc/ndr/reflect`.
