package golang

import (
	"strconv"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/codegen/goprint"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// GenServerHandle generates the registration function and the operation
// dispatcher of the server interface.
func (p *Generator) GenServerHandle(ctx *emit.Env, iff *midl.Interface) {

	n := emit.GoName(ctx, iff.Name) + "Server"

	w := p.W()

	handleParams := []goprint.Param{goprint.Named("ctx", "context.Context"), goprint.Named("opNum", "int"), goprint.Named("r", "ndr.Reader")}
	handleResults := []goprint.Param{goprint.Unnamed(p.ServerOperationType()), goprint.Unnamed("error")}

	p.GenServerRegister(ctx, iff, n)

	w.Blank()
	w.Func(goprint.Func{
		Name:    "New" + n + "Handle",
		Params:  []goprint.Param{goprint.Named("o", n)},
		Results: []goprint.Param{goprint.Unnamed(p.ServerHandleType())},
	}, func() {
		w.Block("return "+goprint.Func{Params: handleParams, Results: handleResults}.Signature(), func() {
			w.Return(goprint.Call(n+"Handle", "ctx", "o", "opNum", "r"))
		})
	})

	w.Blank()
	w.Func(goprint.Func{
		Name:    n + "Handle",
		Params:  append([]goprint.Param{goprint.Named("ctx", "context.Context"), goprint.Named("o", n)}, handleParams[1:]...),
		Results: handleResults,
	}, func() {

		first := 0
		if len(iff.Body.Operations) > 0 {
			first = iff.Body.Operations[0].OpNum
		}

		if first > 0 {
			w.If("opNum < "+strconv.Itoa(first), func() {
				ctx := p.WithInterfaceBaseNamer(ctx, iff)
				w.Comment(iff.BaseName + " base method.")
				w.Return(goprint.Call(p.GoInterfaceTypeName(ctx, iff.Base, func(n string) string {
					return n + "ServerHandle"
				}), "ctx", "o", "opNum", "r"))
			})
		}

		w.Switch("opNum", func() {
			for _, op := range iff.Body.Operations {
				p.GenServerCase(ctx, op)
			}
		})

		w.Return("nil", "nil")
	})

	if p.Target.IsGoDCERPC() {
		p.GenServerPipeHandle(ctx, iff, n)
	}
}

// HasOutPipe reports an operation with an [out] pipe.
func (p *Generator) HasOutPipe(op *midl.Operation) bool {
	for _, param := range op.Params {
		if param.IsPipe() && param.Attrs.Direction.Out {
			return true
		}
	}
	return false
}

// PipeOps returns the operations with pipes and those with an [in] pipe.
func (p *Generator) PipeOps(ops []*midl.Operation) ([]*midl.Operation, []*midl.Operation) {
	var all, in []*midl.Operation
	for _, op := range ops {
		if p.IsUnusedOp(op.Name) {
			continue
		}
		hasPipe, hasIn := false, false
		for _, param := range op.Params {
			if param.IsPipe() {
				hasPipe = true
				hasIn = hasIn || param.Attrs.Direction.In
			}
		}
		if hasPipe {
			all = append(all, op)
		}
		if hasIn {
			in = append(in, op)
		}
	}
	return all, in
}

// GenServerPipeHandle generates, for an interface with pipe operations, New<n>PipeHandle (a
// call.ServerPipeHandle: the pipe operations streamed, the others through New<n>Handle), the
// streaming dispatcher <n>PipeHandle and <n>InPipes (the opnums the engine hands over
// fragment by fragment, co.Registration.Streaming).
func (p *Generator) GenServerPipeHandle(ctx *emit.Env, iff *midl.Interface, n string) {
	pipes, ins := p.PipeOps(iff.Body.Operations)
	if len(pipes) == 0 {
		return
	}
	p.P()
	p.P("//", "New"+n+"PipeHandle", "returns", "the", "dispatcher", "that", "streams", "the", "pipe", "operations;", "register", "it", "as", "the", "handler:")
	p.P("//", "its", "Streaming", "method", "lists", "the", "opnums", "with", "[in]", "pipes.")
	p.Function("New"+n+"PipeHandle(o "+n+") call.ServerPipeHandle", func() {
		p.Composite("return call.ServerPipeHandle", func() {
			p.P("Buffered:", "New"+n+"Handle(o),")
			p.Composite("Pipe: func(ctx context.Context, opNum int, s *call.ServerPipes) (call.PipeOperation, error)", func() {
				p.P("return", n+"PipeHandle(ctx, o, opNum, s)")
			}, ",")
			p.P("InPipes:", n+"InPipes,")
		}, "")
	})
	p.P()
	p.P("//", n+"PipeHandle", "serves", "the", "pipe", "operations", "streaming;", "nil", "for", "the", "others.")
	p.Function(n+"PipeHandle(ctx context.Context, o "+n+", opNum int, s *call.ServerPipes) (call.PipeOperation, error)", func() {
		w := p.W()
		w.Switch("opNum", func() {
			for _, op := range pipes {
				w.Line("case "+strconv.Itoa(op.OpNum)+":", "//", op.Name)
				w.Line("op", ":=", goprint.Amp(p.OpName(ctx, op, emit.AnyParam))+"{}")
				w.If("err := s.ReadHead(ctx, op); err != nil", func() {
					w.Return("nil", "err")
				})
				w.Line("op.BindServerPipes(ctx, s)")
				w.Line("req", ":=", goprint.Amp(p.OpName(ctx, op, emit.InParam)+"{}"))
				w.Line("req." + goprint.Call(p.XXX()+"FromOp", "ctx", "op"))
				w.Line("resp, err", ":=", goprint.Call("o."+p.MethodName(ctx, op), "ctx", "req"))
				w.If("call.IsPipeAsync(err)", func() {
					w.Line("resp, err", "=", "call.WaitPipe[*"+p.OpName(ctx, op, emit.OutParam)+"](ctx)")
				})
				w.Return("resp."+p.XXX()+"ToOp(ctx, op)", "err")
			}
		})
		w.Return("nil", "nil")
	})
	p.P()
	p.P("//", n+"InPipes", "reports", "the", "opnums", "with", "[in]", "pipes.")
	p.Function(n+"InPipes(opNum uint16) bool", func() {
		if len(ins) == 0 {
			p.P("return", "false")
			return
		}
		nums := ""
		for i, op := range ins {
			if i > 0 {
				nums += ", "
			}
			nums += strconv.Itoa(op.OpNum)
		}
		p.P("switch", "opNum", "{")
		p.P("case", nums+":")
		p.P("return", "true")
		p.P("}")
		p.P("return", "false")
	})
}

func (p *Generator) GenServerInterface(ctx *emit.Env, iff *midl.Interface) {

	n := emit.GoName(ctx, iff.Name) + "Server"

	p.P()
	p.P("//", iff.Name, "server interface.")
	p.Interface(n, func() {
		if iff.IsObject() && iff.Base != nil {
			ctx := p.WithInterfaceBaseNamer(ctx, iff)
			p.P()
			p.P("//", iff.BaseName, "base class.")
			p.P(p.GoInterfaceTypeName(ctx, iff.Base, func(n string) string {
				return n + "Server"
			}))
		}
		p.GenServerMethods(ctx, iff.Body.Operations)
	})
}

func (p *Generator) GenUnplementedServer(ctx *emit.Env, iff *midl.Interface) {

	n := "Unimplemented" + emit.GoName(ctx, iff.Name) + "Server"

	p.P()
	p.P("//", "Unimplemented", iff.Name)
	p.Block(goprint.Tokens("type", n, "struct"), func() {
		if iff.IsObject() && iff.Base != nil {
			ctx := p.WithInterfaceBaseNamer(ctx, iff)
			p.P()
			p.P(p.GoInterfaceTypeName(ctx, iff.Base, func(n string) string {
				return "Unimplemented" + n + "Server"
			}))
		}
	})

	p.GenUnimplementedMethods(ctx, n, iff.Body.Operations)
	p.P()
	p.P("var", "_", emit.GoName(ctx, iff.Name)+"Server", "=", p.B("", "*"+n), p.B("", "nil"))
}

// serverFeature generates the server: the server interface, the operation
// dispatcher and the unimplemented server, in server.go.
type serverFeature struct{}

func (serverFeature) Name() string { return "server" }
func (serverFeature) Doc() string {
	return "the server interface, its operation dispatcher and the unimplemented server"
}
func (serverFeature) Requires() []string { return nil }
func (serverFeature) Phases() []Phase    { return []Phase{InFile} }
func (serverFeature) FileName() string   { return "server" }

func (serverFeature) Interface(ctx *emit.Env, p *Generator, iff *midl.Interface, phase Phase) {
	p.GenServerInterface(ctx, iff)
	p.GenServerHandle(ctx, iff)
	p.GenUnplementedServer(ctx, iff)
	p.GenCallbackServer(ctx, iff)
	if p.Target.IsGoDCERPC() {
		p.GenCallbackClient(ctx, iff)
	}
}

// GenServerCase generates the dispatcher case of the operation.
func (p *Generator) GenServerCase(ctx *emit.Env, op *midl.Operation) {
	w := p.W()
	w.Line("case "+strconv.Itoa(op.OpNum)+":", "//", op.Name)
	if p.IsUnusedOp(op.Name) {
		w.Comment(op.Name)
		w.Return("nil", "nil")
		return
	}
	w.Line("op", ":=", goprint.Amp(p.OpName(ctx, op, emit.AnyParam))+"{}")
	w.If("err := op.UnmarshalNDRRequest(ctx, r); err != nil", func() {
		w.Return("nil", "err")
	})
	w.Line("req", ":=", goprint.Amp(p.OpName(ctx, op, emit.InParam)+"{}"))
	w.Line("req." + goprint.Call(p.XXX()+"FromOp", "ctx", "op"))
	w.Line("resp, err", ":=", goprint.Call("o."+p.MethodName(ctx, op), "ctx", "req"))
	w.Return("resp."+p.XXX()+"ToOp(ctx, op)", "err")
}

// GenServerMethods generates the server interface methods of the operations.
func (p *Generator) GenServerMethods(ctx *emit.Env, ops []*midl.Operation) {
	for _, op := range ops {
		// gen operation doc.
		doc, ok := p.MSDN.GetPage(ctx, op.Name)
		if ok {
			p.P()
			p.GenComment(ctx, doc.Documentation)
		} else {
			p.P()
			p.P("//", op.Name, "operation.")
		}
		for _, field := range []string{"Return Values", "Exceptions Thrown"} {
			if doc, ok := doc.GetSection(field); ok {
				p.P("//")
				p.GenComment(ctx, doc.Documentation)
			}
		}
		if p.IsUnusedOp(op.Name) {
			p.P("//", p.MethodName(ctx, op))
			continue
		}

		p.P(p.B(p.MethodName(ctx, op),
			"context.Context",
			"*"+p.OpName(ctx, op, emit.InParam),
		),
			p.B("", "*"+p.OpName(ctx, op, emit.OutParam), "error"))
	}
}

// GenUnimplementedMethods generates the not-implemented methods of the operations.
func (p *Generator) GenUnimplementedMethods(ctx *emit.Env, n string, ops []*midl.Operation) {
	p.P()
	for _, op := range ops {
		if p.IsUnusedOp(op.Name) {
			continue
		}
		p.P("func", p.B("", n), p.B(p.MethodName(ctx, op), "context.Context", "*"+p.OpName(ctx, op, emit.InParam)),
			p.B("", "*"+p.OpName(ctx, op, emit.OutParam), "error"), "{ return nil,", p.ErrNotImplemented(), "}")
	}
}

// GenCallbackServer generates the server interface, the dispatcher and the
// unimplemented server of the [callback] operations, which the client of the
// interface serves; the opnums are the callback sequence.
func (p *Generator) GenCallbackServer(ctx *emit.Env, iff *midl.Interface) {

	if len(iff.Body.Callbacks) == 0 {
		return
	}

	n := emit.GoName(ctx, iff.Name) + "CallbackServer"

	p.P()
	p.P("//", iff.Name, "callback server interface.")
	p.Interface(n, func() {
		p.GenServerMethods(ctx, iff.Body.Callbacks)
	})

	w := p.W()

	handleParams := []goprint.Param{goprint.Named("ctx", "context.Context"), goprint.Named("opNum", "int"), goprint.Named("r", "ndr.Reader")}
	handleResults := []goprint.Param{goprint.Unnamed(p.ServerOperationType()), goprint.Unnamed("error")}

	p.GenServerRegister(ctx, iff, n)

	w.Blank()
	w.Func(goprint.Func{
		Name:    "New" + n + "Handle",
		Params:  []goprint.Param{goprint.Named("o", n)},
		Results: []goprint.Param{goprint.Unnamed(p.ServerHandleType())},
	}, func() {
		w.Block("return "+goprint.Func{Params: handleParams, Results: handleResults}.Signature(), func() {
			w.Return(goprint.Call(n+"Handle", "ctx", "o", "opNum", "r"))
		})
	})

	w.Blank()
	w.Func(goprint.Func{
		Name:    n + "Handle",
		Params:  append([]goprint.Param{goprint.Named("ctx", "context.Context"), goprint.Named("o", n)}, handleParams[1:]...),
		Results: handleResults,
	}, func() {
		w.Switch("opNum", func() {
			for _, op := range iff.Body.Callbacks {
				if p.Target.IsGoDCERPC() && p.HasOutPipe(op) {
					w.Line("case "+strconv.Itoa(op.OpNum)+":", "//", op.Name)
					w.Return("nil", "call.ErrCallbackPipes") // no evidence a callback [out] pipe can work (pipes.md sec 7)
					continue
				}
				p.GenServerCase(ctx, op)
			}
		})
		w.Return("nil", "nil")
	})

	p.P()
	p.P("//", "Unimplemented", iff.Name, "callbacks")
	p.Block(goprint.Tokens("type", "Unimplemented"+n, "struct"), func() {})
	p.GenUnimplementedMethods(ctx, "Unimplemented"+n, iff.Body.Callbacks)
	p.P()
	p.P("var", "_", n, "=", p.B("", "*Unimplemented"+n), p.B("", "nil"))
}

// GenCallbackClient generates the caller of the [callback] operations on the go-dcerpc
// target: New<Iface>CallbackClient(sc) calls them, from inside the server method serving sc,
// on the client of that call (call.CallbackOperation, the same connection and security
// context); a callback with an [out] pipe returns call.ErrCallbackPipes.
func (p *Generator) GenCallbackClient(ctx *emit.Env, iff *midl.Interface) {

	if len(iff.Body.Callbacks) == 0 {
		return
	}

	n := emit.GoName(ctx, iff.Name) + "CallbackClient"
	dn := p.XXX() + "Default" + n

	p.P()
	p.P("//", n, "calls the [callback] operations of", iff.Name, "on the client of a served call.")
	p.Interface(n, func() {
		p.GenServerMethods(ctx, iff.Body.Callbacks)
	})

	p.P()
	p.Structure(dn, func() {
		p.P("sc", "*call.ServerCall")
	})

	for _, op := range iff.Body.Callbacks {

		if p.IsUnusedOp(op.Name) {
			continue
		}

		p.P()
		p.Method("o *"+dn, goprint.Tokens(p.B(p.MethodName(ctx, op),
			"ctx context.Context", "in *"+p.OpName(ctx, op, emit.InParam),
		), p.B("",
			"*"+p.OpName(ctx, op, emit.OutParam), "error",
		)), func() {
			if p.HasOutPipe(op) {
				p.P("return", "nil, call.ErrCallbackPipes") // no evidence a callback [out] pipe can work (pipes.md sec 7)
				return
			}
			p.P("op", ":=", p.B("in."+p.XXX()+"ToOp", "ctx", "nil"))
			p.If(goprint.Tokens("err :=", p.B("call.CallbackOperation", "ctx", "o.sc", "op"), "; err != nil"), func() {
				p.P("return", "nil, err")
			})
			p.P("out", ":=", p.Amp(p.OpName(ctx, op, emit.OutParam)+"{}"))
			p.P(p.B("out."+p.XXX()+"FromOp", "ctx", "op"))

			p.GenReturnError(ctx, op)

			p.P("return", "out, nil")
		})
	}

	p.P()
	p.P("//", "New"+n, "returns the callback client of the call sc serves.")
	p.Function(goprint.Tokens(p.B("New"+n, "sc *call.ServerCall"), n), func() {
		p.P("return", p.Amp(dn+"{sc: sc}"))
	})
}

// GenServerRegister generates Register<n>, which registers the dispatcher on a go-msrpc
// connection. The go-dcerpc target has none: New<n>Handle returns a call.ServerHandle, a
// call.Handler the application registers with its engine (co.Server) under the syntax.
func (p *Generator) GenServerRegister(ctx *emit.Env, iff *midl.Interface, n string) {
	if p.Target.IsGoDCERPC() {
		return
	}
	w := p.W()
	w.Blank()
	w.Func(goprint.Func{
		Name:   "Register" + n,
		Params: []goprint.Param{goprint.Named("conn", "dcerpc.Conn"), goprint.Named("o", n), goprint.Named("opts", "...dcerpc.Option")},
	}, func() {
		w.Line(goprint.Call("conn.RegisterServer", goprint.Call("New"+n+"Handle", "o"),
			goprint.Call("append", "opts", goprint.Call("dcerpc.WithAbstractSyntax", p.SyntaxName(ctx, iff)))+"..."))
	})
}

// ServerHandleType is the type New<Iface>ServerHandle returns.
func (p *Generator) ServerHandleType() string {
	if p.Target.IsGoDCERPC() {
		return "call.ServerHandle"
	}
	return "dcerpc.ServerHandle"
}

// ServerOperationType is the operation type the dispatcher returns.
func (p *Generator) ServerOperationType() string {
	if p.Target.IsGoDCERPC() {
		return "ndr.Operation"
	}
	return "dcerpc.Operation"
}

// ErrNotImplemented is the error of an unimplemented server method.
func (p *Generator) ErrNotImplemented() string {
	if p.Target.IsGoDCERPC() {
		return "call.ErrNotImplemented"
	}
	return "dcerpc.ErrNotImplemented"
}
