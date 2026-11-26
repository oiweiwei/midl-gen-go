package ndrcodec

// The static types the differential tests compare against are generated from
// testdata/t1.idl and t2.idl, with only the core (no client, no server).
//
//go:generate go run github.com/oiweiwei/midl-gen-go generate --features none -I testdata --pkg github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/ -o internal/gen testdata/t1.idl testdata/t2.idl testdata/t3.idl testdata/t4.idl
//go:generate go run github.com/oiweiwei/midl-gen-go generate --features client -I testdata --pkg github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/ -o internal/gen testdata/t5.idl
