package ndr

// typedMethods maps the Go wire type of a primitive to the go-dcerpc ndr typed method suffix
// and the Go type of its argument.
var typedMethods = map[string][2]string{
	"bool":         {"Bool", "bool"},
	"byte":         {"Uint8", "uint8"},
	"uint8":        {"Uint8", "uint8"},
	"int8":         {"Int8", "int8"},
	"uint16":       {"Uint16", "uint16"},
	"int16":        {"Int16", "int16"},
	"uint32":       {"Uint32", "uint32"},
	"int32":        {"Int32", "int32"},
	"uint64":       {"Uint64", "uint64"},
	"int64":        {"Int64", "int64"},
	"float32":      {"Float32", "float32"},
	"float64":      {"Float64", "float64"},
	"ndr.Int3264":  {"Int3264", "int64"},
	"ndr.Uint3264": {"Uint3264", "uint64"},
}

// typedEnums maps the Go wire type of an enum to the go-dcerpc ndr typed method suffix.
var typedEnums = map[string][2]string{
	"uint16": {"Enum16", "uint16"},
	"uint32": {"Enum32", "uint32"},
}

// TypedArg returns the argument of a typed method: value as is when its Go type is the
// method's (valueType empty means an untyped constant), else converted to base.
func TypedArg(base, valueType, value string) string {
	if valueType == "" || valueType == base || (valueType == "byte" && base == "uint8") {
		return value
	}
	return base + "(" + value + ")"
}

// TypedPtrArg is TypedArg for the pointer argument of a typed read method.
func TypedPtrArg(base, valueType, ptr string) string {
	if valueType == base || (valueType == "byte" && base == "uint8") {
		return ptr
	}
	return "(*" + base + ")(" + ptr + ")"
}

// GenWriteTyped emits the write of a primitive or enum: w.WriteData(data) / w.WriteEnum(data)
// for go-msrpc (method "WriteData" / "WriteEnum"), the typed method for go-dcerpc when the wire
// type has one.
func (p *TypeGenerator) GenWriteTyped(method, data, wireType, valueType, value string) {
	if valueType == "bool" {
		// a one-octet boolean kind held in a Go bool (WriteData writes it as such).
		wireType = "bool"
	}
	table := typedMethods
	if method == "WriteEnum" {
		table = typedEnums
	}
	if m, ok := table[wireType]; ok && p.Target.IsGoDCERPC() {
		p.CheckErr(p.B("w.Write"+m[0], TypedArg(m[1], valueType, value)))
		return
	}
	p.CheckErr(p.B("w."+method, data))
}

// GenReadTyped emits the read of a primitive or enum: w.ReadData(data) / w.ReadEnum(data) for
// go-msrpc, the typed method on ptr for go-dcerpc when the wire type has one.
func (p *TypeGenerator) GenReadTyped(method, data, wireType, valueType, ptr string) {
	if valueType == "bool" {
		// a one-octet boolean kind held in a Go bool (WriteData writes it as such).
		wireType = "bool"
	}
	table := typedMethods
	if method == "ReadEnum" {
		table = typedEnums
	}
	if m, ok := table[wireType]; ok && p.Target.IsGoDCERPC() {
		p.CheckErr(p.B("w.Read"+m[0], TypedPtrArg(m[1], valueType, ptr)))
		return
	}
	p.CheckErr(p.B("w."+method, data))
}
