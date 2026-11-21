# dyn: dynamic bindings

Speak an RPC interface from its IDL file at run time, without generated code, the way
protoreflect and dynamicpb do for protobuf:

```
desc.LoadIDL("svc.idl", midl.WithInclude(dir))   // descriptors of the file and its imports
       |
       v
ndrcodec.NewBuilder(registry).Field(f)           // a codec of the values of a field
       |
       v
ndr.Marshal(ndrcodec.Marshaler(codec, value))    // the bytes generated code would write
```

* `desc` (in the module of the generator) describes what the IDL declares: files, interfaces,
  operations, requests and responses as messages, named types, and for every field its resolved
  type (`desc.Chain`) with the pointer semantics of its use site (`desc.Site`).
* `dyn/ndrcodec` (a module of its own, because it drives the runtime of go-msrpc, which the
  generator does not depend on) turns descriptors into codecs.

## ndrcodec

Codecs are built from small generic combinators and are usable on their own for static types:

| combinator | codec of |
|---|---|
| `Prim[T]()` | a primitive, aligned to its size |
| `FixedArray[T](n, elem)` | `[]T` of exactly n elements |
| `Conformant[T](elem)` | `[]T` with the size word in front (the size is the length) |
| `UTF16String(terminated)`, `CharString(terminated)` | a string, written by the runtime's helpers |
| `Pointer[T](elem)` | `*T`, a unique pointer: the referent is written with the deferred data |
| `StructOf(align, fields...)` | a `Struct` (`map[string]any`), aligned to the symbolic alignment of `desc/ndr` |
| `Any(codec)` | the same codec for dynamic values (`Codec[any]`) |

The Builder adds what depends on the IDL: the size of an array is a `size_is` expression over the
other members of the struct (an `env`, captured when a pointer's referent is queued, because the
referent is written later in a context of its own), a pointer to a conformant array is there if the
array is not nil *or* its size is not zero (as in generated code), and the size words of the array
that ends a struct are hoisted in front of the outermost struct (`ndr.SizeInfo` in the context),
before its alignment gap.

`Unmarshal` takes a continuation (`set func(T)`) instead of a destination: a pointer's referent
is read later, from the runtime's deferred data, and the unique pointers of the runtime never
call a setter for it. The caller decides where a value lands, so it is stable until the data
arrives.

Dynamic values: Go primitives (`char` is `uint8`, `wchar_t` is `uint16`), `Struct` for structs,
`[]any` for arrays, `*any` for pointers (`nil` is the null pointer). The codec does not convert: an
`int` where the IDL says `short` is an error that names the field.

### What is supported

Primitives, fixed arrays, structs (nested, with the alignment of the IDL), unique pointers; strings
behind a pointer (`[string] wchar_t *`, `char *`); conformant arrays (`size_is`, one dimension), through
a pointer or ending a struct, and conformant structs, nested or not.

Anything else is an `UnsupportedError` that says what and where, never a silent mis-marshal:
`[ref]` and `[ptr]` pointers, varying and conformant-varying arrays, fixed strings, multi-dimensional
arrays, enumerations, unions, pipes, operations (requests and responses), COM.

### How it is tested

Differentially: `testdata/t1.idl` is compiled by the generator (core only, `--features none`)
into `internal/gen`; each test marshals the same value with the generated type and with the
dynamic codec, compares the bytes, reads them back both ways, and has generated code read what
the dynamic codec wrote. A construct is supported when it passes this.

The module is built against the sibling checkouts of go-msrpc and midl-gen-go (see `go.mod`)
until they are released together. Regenerate the static types with `go generate`.
