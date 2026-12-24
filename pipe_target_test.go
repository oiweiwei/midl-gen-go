package main

import (
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
)

// The go-dcerpc pipe API (tracking/design/pipes.md sec 5, 6) and the unchanged go-msrpc one.
func TestGoDCERPCPipes(t *testing.T) {
	files, err := GenFixture(t, emit.TargetGoDCERPC, "fx_pipe")
	if err != nil {
		t.Fatal(err)
	}
	v1, server := files["v1.go"], files["server.go"]
	for _, tc := range []struct{ file, text, want string }{
		{"v1.go", v1, "type BytePipe interface {\n\tRecv(context.Context, []byte) (int, error)\n\tWrite(context.Context, []byte) error\n}"},
		{"v1.go", v1, "var BytePipeCodec = call.ChunkCodec[uint8]{"},
		{"v1.go", v1, "var RefsPipeCodec = call.ChunkCodec[*Refs]{"},
		{"v1.go", v1, "Pointers: true,"},
		{"v1.go", v1, "func NewBytePipeFrom(r io.Reader) BytePipe {"},
		{"v1.go", v1, "func NewPairPipeFromSlice(v []*Pair) PairPipe {"},
		{"v1.go", v1, "func NewU32PipeFunc(fn func(context.Context, []uint32) error) U32Pipe {"},
		{"v1.go", v1, "// Deprecated: use NewBytePipeFromSlice, NewBytePipeFunc or call.NewPipe."},
		{"v1.go", v1, "func (o *xxx_BytePipe) Recv(ctx context.Context, buf []byte) (int, error) {"},
		{"v1.go", v1, "if err := call.MarshalPipe(ctx, w, &BytePipeCodec, o.Data, 0); err != nil {"},
		{"v1.go", v1, "if err := call.UnmarshalPipe(ctx, w, &BytePipeCodec, o.Data, 0); err != nil {"},
		{"v1.go", v1, "func (o *xxx_TwoOperation) PipeDirs() call.PipeDir {\n\treturn call.PipeDirIn | call.PipeDirOut\n}"},
		{"v1.go", v1, "func (o *xxx_TwoOperation) MarshalNDRRequestHead(ctx context.Context, w ndr.Writer) error {"},
		{"v1.go", v1, "func (o *xxx_TwoOperation) UnmarshalNDRResponseTail(ctx context.Context, w ndr.Reader) error {"},
		{"v1.go", v1, "call.NewPipeEncoder(ctx, ts, &U32PipeCodec, o.A),\n\t\tcall.NewPipeEncoder(ctx, ts, &PairPipeCodec, o.B),"},
		{"v1.go", v1, "call.NewPipeDecoder(ctx, ts, &PairPipeCodec, o.C, maxChunk),\n\t\tcall.NewPipeDecoder(ctx, ts, &U32PipeCodec, o.D, maxChunk),"},
		{"v1.go", v1, "o.C = call.NewServerPipeOut(s, &PairPipeCodec)"},
		{"v1.go", v1, "if err := call.InvokePipeOperation(ctx, o.cc, c, op); err != nil {"},
		{"v1.go", v1, "SourceStream(context.Context, *SourceRequest, ...call.CallOption) *call.Stream[*SourceResponse]"},
		{"server.go", server, "func NewFxPipeServerPipeHandle(o FxPipeServer) call.ServerPipeHandle {"},
		{"server.go", server, "case 0, 2, 3:"},
		{"server.go", server, "resp, err = call.WaitPipe[*SinkResponse](ctx)"},
		{"server.go", server, "return nil, call.ErrCallbackPipes"},
	} {
		if !strings.Contains(tc.text, tc.want) {
			t.Errorf("%s: missing %q", tc.file, tc.want)
		}
	}
	// wire order: the [out] pipes before the other [out] values [M [EXP-PIPE-007]]
	resp := v1[strings.Index(v1, "func (o *xxx_SourceOperation) MarshalNDRResponse("):]
	if p, h := strings.Index(resp, "// data {out}"), strings.Index(resp, "// head {out}"); p < 0 || h < 0 || p > h {
		t.Errorf("Source response: pipe at %d, head at %d", p, h)
	}
	if _, err := GenFixture(t, emit.TargetGoDCERPC, "fx_pipe_bad"); err == nil || !strings.Contains(err.Error(), "conformant") {
		t.Errorf("pipe of a conformant struct: %v, want a refusal", err)
	}
	// the default target keeps the go-msrpc channel API and declaration order
	ms, err := GenFixture(t, emit.TargetGoMSRPC, "fx_pipe")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ms["v1.go"], "Pipe() <-chan []byte") || strings.Contains(ms["v1.go"], "call.") {
		t.Error("go-msrpc target pipe API changed")
	}
	if _, err := GenFixture(t, emit.TargetGoMSRPC, "fx_pipe_bad"); err != nil {
		t.Errorf("go-msrpc target refuses what it generated before: %v", err)
	}
}
