package ndrdesc

// The static types the differential tests compare against are generated from
// testdata/t1.idl and t2.idl, with only the core (no client, no server).
//
//go:generate go run github.com/oiweiwei/midl-gen-go generate --features none -I testdata --pkg github.com/oiweiwei/midl-gen-go/dyn/ndrdesc/internal/gen/ -o internal/gen testdata/t1.idl testdata/t2.idl testdata/t3.idl testdata/t4.idl
//go:generate go run github.com/oiweiwei/midl-gen-go generate --features client -I testdata --pkg github.com/oiweiwei/midl-gen-go/dyn/ndrdesc/internal/gen/ -o internal/gen testdata/t5.idl
// internal/gen/t6 is the one file of the COM interface generated against the IDL of go-msrpc (dcom.idl is needed
// for ORPCTHIS and ORPCTHAT), so it imports the dcom package of go-msrpc; to regenerate it:
//
//	midl-gen-go generate --features client --pkg github.com/oiweiwei/go-msrpc/msrpc/ -I testdata -I $GO_MSRPC/idl -I $GO_MSRPC/idl/h -o /tmp/t6 testdata/t6.idl
//
// and copy /tmp/t6/t6/ifoo/v0/v0.go to internal/gen/t6/ifoo/v0/.
