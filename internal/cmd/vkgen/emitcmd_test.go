package main

import (
	"bytes"
	"testing"
)

// A float is passed in place, as its bits, and Kinds marks it, so ccall puts
// it in the register or stack slot the ABI gives it. uintptr(x) truncated it,
// and numbering the floats apart from the integers placed them wrong on
// Windows, which numbers the two together.
func TestEmitCallFloats(t *testing.T) {
	cb := fieldDef{Name: "commandBuffer", Type: "CommandBuffer"}
	f32 := func(n string) fieldDef { return fieldDef{Name: n, Type: "float32"} }
	for _, tc := range []struct {
		f    vkFn
		want string
	}{
		{vkFn{VarName: "pCmdSetDepthBias", Params: []fieldDef{cb, f32("depthBiasConstantFactor"), f32("depthBiasClamp"), f32("depthBiasSlopeFactor")}},
			"\tc1 := ccall.F32(depthBiasConstantFactor)\n" +
				"\tc2 := ccall.F32(depthBiasClamp)\n" +
				"\tc3 := ccall.F32(depthBiasSlopeFactor)\n" +
				"\tfr := &ccall.Frame{Kinds: ccall.Float32<<4 | ccall.Float32<<8 | ccall.Float32<<12}\n" +
				"\tfr.Call4(pCmdSetDepthBias, uintptr(commandBuffer), c1, c2, c3)\n"},
		{vkFn{VarName: "pMixed", Params: []fieldDef{f32("a"), {Name: "n", Type: "uint32"}, {Name: "b", Type: "float64"}, {Name: "p", Type: "*Rect2D"}}},
			"\tc0 := ccall.F32(a)\n" +
				"\tc2 := ccall.F64(b)\n" +
				"\tfr := &ccall.Frame{Kinds: ccall.Float32 | ccall.Float64<<8}\n" +
				"\tfr.Call4(pMixed, c0, uintptr(n), c2, uintptr(unsafe.Pointer(p)))\n" +
				"\truntime.KeepAlive(p)\n"},
		{vkFn{VarName: "pFloatRet", Params: []fieldDef{cb}, Ret: "float32"},
			"\tfr := new(ccall.Frame)\n" +
				"\tfr.Call1(pFloatRet, uintptr(commandBuffer))\n" +
				"\treturn fr.Float32Result()\n"},
		{vkFn{VarName: "pCmdDraw", Params: []fieldDef{cb, {Name: "vertexCount", Type: "uint32"}}},
			"\tnew(ccall.Frame).Call2(pCmdDraw, uintptr(commandBuffer), uintptr(vertexCount))\n"},
		{vkFn{VarName: "pGetError", Params: []fieldDef{cb}, Ret: "Result"},
			"\tr1 := new(ccall.Frame).Call1(pGetError, uintptr(commandBuffer))\n\treturn Result(r1)\n"},
	} {
		var b bytes.Buffer
		emitCall(&b, testConverter(), tc.f)
		if got := b.String(); got != tc.want {
			t.Errorf("%s:\ngot:\n%s\nwant:\n%s", tc.f.VarName, got, tc.want)
		}
	}
}

// Kinds marks every float, and each integer past the eighth that is narrower
// than 8 bytes, since Apple's arm64 packs those on the stack by size. The
// width is that of the Go type the parameter is declared as: a bitmask is
// uint32 or uint64, a non-dispatchable handle uintptr.
func TestKinds(t *testing.T) {
	reg, err := loadRegistry("vk.xml")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := newConverter(reg, "vulkan")
	if err != nil {
		t.Fatal(err)
	}
	e := &emitter{conv: conv, reg: reg, fs: &featureSet{}, api: "vulkan"}
	cmds := map[string]xcommand{}
	for _, c := range reg.Commands.Command {
		if c.Alias == "" && (c.API == "" || apiMatches(c.API, "vulkan")) {
			cmds[c.Proto.pname] = c
		}
	}
	for name, want := range map[string]string{
		"vkCmdPipelineBarrier": "ccall.Int32<<32",
		"vkCmdTraceRaysNV":     "ccall.Int32<<48 | ccall.Int32<<52 | ccall.Int32<<56",
		"vkCmdDraw":            "",
	} {
		c, ok := cmds[name]
		if !ok {
			t.Errorf("%s is not in vk.xml", name)
			continue
		}
		f, err := e.resolveCmd(c)
		if err != nil {
			t.Error(err)
			continue
		}
		if got := conv.kinds(f); got != want {
			t.Errorf("%s: Kinds %q, want %q", name, got, want)
		}
	}
	for typ, want := range map[string]string{
		"Format":              "Int32",
		"Bool32":              "Int32",
		"ImageUsageFlags":     "Int32",
		"PipelineStageFlags2": "Int",
		"DeviceSize":          "Int",
		"Buffer":              "Int",
		"CommandBuffer":       "Int",
		"*Rect2D":             "Int",
		"uint16":              "Int16",
		"uint8":               "Int8",
		"float64":             "Float64",
	} {
		if got := conv.argKind(typ); got != want {
			t.Errorf("kind of %s: %s, want %s", typ, got, want)
		}
	}
}
