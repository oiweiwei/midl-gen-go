package ndr

import (
	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/codegen/goprint"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
)

func (p *TypeGenerator) GenPipeField(ctx *emit.Env, typ *midl.Type) *midl.Field {
	return &midl.Field{
		Attrs: &midl.FieldAttr{NoSizeLimit: false},
		Type: &midl.Type{
			Kind:  midl.TypeArray,
			Array: &midl.Array{Bound: midl.ArrayBound{Upper: -1, Lower: 0}},
			Attrs: &midl.TypeAttr{},
			Elem:  typ.Elem,
		},
	}
}

func (p *TypeGenerator) GenPipe(ctx *emit.Env) {

	if p.Target.IsGoDCERPC() {
		p.GenPipeDCERPC(ctx)
		return
	}

	p.P("//", p.GoTypeName, "type", "represents", emit.RPCName(p.Alias()), "RPC", "pipe.")
	if p.Doc != nil {
		p.P("//")
		p.GenComment(ctx, p.Doc.Documentation)
	}
	if len(p.Layer().DocString) > 0 {
		p.P("//")
		p.GenCommentLine(ctx, p.Layer().DocString)
	}

	p.Block(goprint.Tokens("type", p.GoTypeName, "interface"), func() {
		p.P("Pipe()", "<-chan", p.GoFieldTypeName(ctx, p.Layer(), p.GenPipeField(ctx, p.Type())))
		p.P("Send(v", p.GoFieldTypeName(ctx, p.Layer(), p.GenPipeField(ctx, p.Type()))+")")
		p.P("Append(v", p.GoFieldTypeName(ctx, p.Layer(), p.GenPipeField(ctx, p.Type()))+")")
		p.P("Recv()", p.B("", p.GoFieldTypeName(ctx, p.Layer(), p.GenPipeField(ctx, p.Type())), "bool"))
		p.P("Close()", "error")
	})

	field := p.GenPipeField(ctx, p.Type())

	p.P()
	p.P("//", "Pipe", "provides", "a", "channel-based", "interface", "to", "send", "data", "to", "the", "RPC", "server.")
	p.P("//", "Note: pipe must be closed after use to avoid resource leaks.")
	p.Block(goprint.Tokens("type", p.XXX()+p.GoTypeName, "struct"), func() {
		p.P("p", "chan", p.GoFieldTypeName(ctx, p.Layer(), field))
		p.P("recv", "[]", p.GoFieldTypeName(ctx, p.Layer(), field))
	})

	p.P()
	p.P("//", "New"+p.XXX()+p.GoTypeName, "creates", "a", "new", p.GoTypeName, "instance.")
	p.Function(goprint.Tokens("New"+p.GoTypeName+"()", p.GoTypeName), func() {
		p.Composite("return &"+p.XXX()+p.GoTypeName, func() {
			p.P("p: make(chan", p.GoFieldTypeName(ctx, p.Layer(), field), "),")
		}, "")
	})

	p.P()
	p.Method("o *"+p.XXX()+p.GoTypeName, goprint.Tokens("Pipe() <-chan", p.GoFieldTypeName(ctx, p.Layer(), field)), func() {
		p.P("return", "o.p")
	})

	p.P()
	p.P("//", "Send", "sends", "data", "to", "the", "RPC", "server", "via", "the", "pipe.")
	p.Method("o *"+p.XXX()+p.GoTypeName, goprint.Tokens("Send(v", p.GoFieldTypeName(ctx, p.Layer(), field)+")"), func() {
		p.If("o != nil && o.p != nil", func() {
			p.P("o.p <- v")
		})
	})

	// append to pipe.
	p.P()
	p.P("//", "Append", "appends", "data", "to", "the", "internal", "buffer", "of", "the", "pipe.")
	p.Method("o *"+p.XXX()+p.GoTypeName, goprint.Tokens("Append(v", p.GoFieldTypeName(ctx, p.Layer(), field)+")"), func() {
		p.If("o != nil", func() {
			p.P("o.recv =", "append(o.recv, v)")
		})
	})

	// receive first item of recv.
	p.P()
	p.P("//", "Recv", "receives", "data", "from", "the", "internal", "buffer", "of", "the", "pipe.")
	p.Method("o *"+p.XXX()+p.GoTypeName, goprint.Tokens("Recv()", p.B("", p.GoFieldTypeName(ctx, p.Layer(), field), "bool")), func() {
		p.If("o != nil", func() {
			p.If("len(o.recv) > 0", func() {
				p.P("v", ":=", "o.recv[0]")
				p.P("o.recv", "=", "o.recv[1:]")
				p.P("return", "v", ",", "true")
			})
		})
		p.P("return", p.GoTypeZeroValue(ctx, p.Layer(), field, desc.Of(field)), ",", "false")
	})

	p.Method("o *"+p.XXX()+p.GoTypeName, "Close() error", func() {
		p.If("o != nil && o.p != nil", func() {
			p.P("close(o.p)")
		})
		p.P("return", "nil")
	})

}

// GenPipeElemField is the field of one pipe element (the element of the chunk array).
func (p *TypeGenerator) GenPipeElemField(ctx *emit.Env, typ *midl.Type) *midl.Field {
	return &midl.Field{Attrs: &midl.FieldAttr{}, Type: typ.Elem}
}

// GenPipeDCERPC generates the pipe of the go-dcerpc target (tracking/design/pipes.md sec 5,
// 6): one interface for both directions (the stub pulls Recv for an [in] pipe and calls
// Write per received chunk for an [out] pipe), the element codec, constructors, and the
// buffered channel adapter of the go-msrpc API with its methods deprecated.
func (p *TypeGenerator) GenPipeDCERPC(ctx *emit.Env) {

	field := p.GenPipeField(ctx, p.Type())
	elem := p.GenPipeElemField(ctx, p.Type())
	chunkT := p.GoFieldTypeName(ctx, p.Layer(), field)
	elemT := p.GoFieldTypeName(ctx, p.Layer(), elem)
	name := p.GoTypeName
	adapter := p.XXX() + name

	p.P("//", name, "type", "represents", emit.RPCName(p.Alias()), "RPC", "pipe: the stub pulls Recv for an [in]")
	p.P("//", "pipe (io.EOF ends it) and calls Write with every received chunk of an [out] pipe.")
	if p.Doc != nil {
		p.P("//")
		p.GenComment(ctx, p.Doc.Documentation)
	}
	if len(p.Layer().DocString) > 0 {
		p.P("//")
		p.GenCommentLine(ctx, p.Layer().DocString)
	}
	p.Interface(name, func() {
		p.P("Recv(context.Context,", chunkT+")", "(int, error)")
		p.P("Write(context.Context,", chunkT+")", "error")
	})

	p.P()
	p.P("//", name+"Codec", "codes", "one", name, "element.")
	p.Composite(goprint.Tokens("var", name+"Codec", "=", "call.ChunkCodec["+elemT+"]"), func() {
		p.Composite(goprint.Tokens("Marshal: func(ctx context.Context, w ndr.Writer, v *"+elemT+") error"), func() {
			p.P("_v", ":=", "*v")
			p.GenFieldMarshalNDR(ctx.WithVarName("_v"), elem, desc.Of(elem))
			p.P("return", "nil")
		}, ",")
		p.Composite(goprint.Tokens("Unmarshal: func(ctx context.Context, w ndr.Reader, v *"+elemT+") error"), func() {
			p.P("_v", ":=", "*v")
			p.GenFieldUnmarshalNDR(ctx.WithVarName("_v"), elem, desc.Of(elem))
			p.P("*v", "=", "_v")
			p.P("return", "nil")
		}, ",")
		if ndr.IsDeferrable(desc.Of(elem)) {
			p.P("Pointers:", "true,")
		}
	}, "")

	p.P()
	p.P("//", "New"+name+"FromSlice", "returns", "an", "[in]", "pipe", "that", "sends", "v.")
	p.Function(goprint.Tokens("New"+name+"FromSlice(v", chunkT+")", name), func() {
		p.P("return", "&call.SlicePipe["+elemT+"]{Elems: v}")
	})
	if elemT == "byte" || elemT == "uint8" {
		p.P()
		p.P("//", "New"+name+"From", "returns", "an", "[in]", "pipe", "that", "sends", "what", "r", "reads.")
		p.Function(goprint.Tokens("New"+name+"From(r io.Reader)", name), func() {
			p.P("return", "&call.ReaderPipe{Reader: r}")
		})
	}
	p.P()
	p.P("//", "New"+name+"Func", "returns", "an", "[out]", "pipe", "that", "calls", "fn", "with", "every", "chunk.")
	p.Function(goprint.Tokens("New"+name+"Func(fn func(context.Context,", chunkT+")", "error)", name), func() {
		p.P("return", "call.PipeFunc["+elemT+"](fn)")
	})

	p.P()
	p.P("//", adapter, "is", "the", "channel", "and", "buffer", "pipe", "of", "the", "go-msrpc", "API", "(buffered).")
	p.Structure(adapter, func() {
		p.P("p", "chan", chunkT)
		p.P("recv", "[]", chunkT)
	})

	p.P()
	p.P("//", "New"+name, "creates", "the", "buffered", name+".")
	p.P("//")
	p.P("// Deprecated: use New" + name + "FromSlice, New" + name + "Func or call.NewPipe.")
	p.Function(goprint.Tokens("New"+name+"()", "*"+adapter), func() {
		p.P("return", "&"+adapter+"{p: make(chan", chunkT+")}")
	})

	p.P()
	p.P("// Deprecated: the stub pulls Recv.")
	p.Method("o *"+adapter, goprint.Tokens("Pipe() <-chan", chunkT), func() {
		p.P("return", "o.p")
	})

	p.P()
	p.P("// Send sends v to the server through the channel (an [in] pipe).")
	p.P("//")
	p.P("// Deprecated: implement Recv or use New" + name + "FromSlice.")
	p.Method("o *"+adapter, goprint.Tokens("Send(v", chunkT+")"), func() {
		p.If("o != nil && o.p != nil", func() {
			p.P("o.p <- v")
		})
	})

	p.P()
	p.P("// Append appends v to the internal buffer of the pipe.")
	p.P("//")
	p.P("// Deprecated: use Write.")
	p.Method("o *"+adapter, goprint.Tokens("Append(v", chunkT+")"), func() {
		p.If("o != nil", func() {
			p.P("o.recv =", "append(o.recv, v)")
		})
	})

	p.P()
	p.P("// Write appends a copy of v to the internal buffer (an [out] pipe, buffered).")
	p.Method("o *"+adapter, goprint.Tokens("Write(ctx context.Context, v", chunkT+")", "error"), func() {
		p.P("o.Append(append(", chunkT+"(nil), v...))")
		p.P("return", "nil")
	})

	p.P()
	p.P("// Recv returns the buffered elements, then those sent on the channel until Close.")
	p.Method("o *"+adapter, goprint.Tokens("Recv(ctx context.Context, buf", chunkT+")", "(int, error)"), func() {
		p.For("len(o.recv) == 0", func() {
			p.If("o.p == nil", func() {
				p.P("return", "0, io.EOF")
			})
			p.P("var", "v", chunkT)
			p.P("var", "ok", "bool")
			p.Block("select", func() {
				p.P("case", "v, ok = <-o.p:")
				p.P("case", "<-ctx.Done():")
				p.P("return", "0, ctx.Err()")
			})
			p.If("!ok", func() {
				p.P("o.p", "=", "nil")
				p.P("return", "0, io.EOF")
			})
			p.If("len(v) > 0", func() {
				p.P("o.recv", "=", "append(o.recv, v)")
			})
		})
		p.P("n", ":=", "copy(buf, o.recv[0])")
		p.If("o.recv[0] = o.recv[0][n:]; len(o.recv[0]) == 0", func() {
			p.P("o.recv", "=", "o.recv[1:]")
		})
		p.P("return", "n, nil")
	})

	p.P()
	p.P("// Deprecated: Close ends the channel of Send.")
	p.Method("o *"+adapter, "Close() error", func() {
		p.If("o != nil && o.p != nil", func() {
			p.P("close(o.p)")
		})
		p.P("return", "nil")
	})
}
