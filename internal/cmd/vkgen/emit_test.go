package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// guardEmitter runs the generator over the vendored registry as main does, as
// far as computeGuards.
func guardEmitter(t *testing.T) *emitter {
	t.Helper()
	reg, err := loadRegistry("vk.xml")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := newConverter(reg, "vulkan")
	if err != nil {
		t.Fatal(err)
	}
	fs, err := reg.resolve("vulkan", 1.4, defaultExtensions, true)
	if err != nil {
		t.Fatal(err)
	}
	e := &emitter{conv: conv, reg: reg, fs: fs, pkg: "vulkan", api: "vulkan", consts: map[string]int64{}}
	for _, d := range fs.enumConsts[""] {
		v := strings.TrimSuffix(strings.TrimSuffix(d.Value, "ULL"), "U")
		if n, err := strconv.ParseInt(v, 0, 64); err == nil {
			e.consts[d.Name] = n
		}
	}
	e.computeNeed()
	if err := e.initLayouts(); err != nil {
		t.Fatal(err)
	}
	if err := e.buildStructs(); err != nil {
		t.Fatal(err)
	}
	e.computeGuards()
	return e
}

// guardMacro is the feature or extension macro each alternative of a guard
// tests first.
var guardMacro = regexp.MustCompile(`(?:^\(?|\|\| \()defined\((VK_\w+)\)`)

// A struct is compiled only under a feature or extension whose <require> names
// the struct itself. One that names only an alias does not declare it in a
// header from before the promotion that renamed it: VK_NV_copy_memory_indirect
// guarded VkCopyMemoryIndirectCommandKHR, and Ubuntu 24.04's 1.3.275 headers,
// which have that extension and only the NV name, failed to compile.
func TestGuardsNameTheStructItself(t *testing.T) {
	e := guardEmitter(t)
	requires := map[string]map[string]bool{} // struct -> macros that require it
	add := func(macro string, rqs []xrequire) {
		for _, rq := range rqs {
			if rq.API != "" && !apiMatches(rq.API, e.api) {
				continue
			}
			for _, ty := range rq.Type {
				if requires[ty.Name] == nil {
					requires[ty.Name] = map[string]bool{}
				}
				requires[ty.Name][macro] = true
			}
		}
	}
	for _, f := range e.reg.Feature {
		if apiMatches(f.API, e.api) {
			add("VK_VERSION_"+strings.ReplaceAll(f.Number, ".", "_"), f.Require)
		}
	}
	selected := map[string]bool{}
	for _, x := range e.fs.extensions {
		selected[x] = true
	}
	for _, x := range e.reg.Extensions.Extension {
		if selected[x.Name] {
			add(x.Name, x.Require)
		}
	}
	for _, sd := range e.structs {
		g := e.guard[sd.VkName]
		if strings.Contains(g, "VK_HEADER_VERSION") {
			continue // no <require> names it; checked by current headers only
		}
		ms := guardMacro.FindAllStringSubmatch(g, -1)
		if len(ms) == 0 {
			t.Errorf("%s: guard %q names no feature or extension", sd.VkName, g)
		}
		for _, m := range ms {
			if !requires[sd.VkName][m[1]] {
				t.Errorf("%s: guarded on %s, whose <require> does not name it", sd.VkName, m[1])
			}
		}
		if len(ms) != len(requires[sd.VkName]) {
			t.Errorf("%s: guard %q has %d alternatives, %d features and extensions require it",
				sd.VkName, g, len(ms), len(requires[sd.VkName]))
		}
	}
	if g := e.guard["VkCopyMemoryIndirectCommandKHR"]; !strings.HasPrefix(g, "defined(VK_KHR_copy_memory_indirect)") {
		t.Errorf("VkCopyMemoryIndirectCommandKHR: guard %q, want VK_KHR_copy_memory_indirect's", g)
	}
}

// A struct no <require> names, reached only through an alias or as a member,
// is checked only by headers at least as new as the registry: nothing says
// when its name appeared.
func TestGuardWithoutRequire(t *testing.T) {
	e := &emitter{
		api: "vulkan",
		reg: &registry{},
		conv: &converter{alias: map[string]string{
			"VkOldNameEXT": "VkNewNameKHR",
		}},
		fs: &featureSet{
			typeOrder: []string{"VkOldNameEXT", "VkHolder"},
			typeGuard: map[string][]string{
				"VkOldNameEXT": {"defined(VK_EXT_old)"},
				"VkHolder":     {"defined(VK_EXT_a)", "defined(VK_EXT_b)"},
			},
		},
		structs: map[string]*structDef{
			"NewNameKHR": {VkName: "VkNewNameKHR", Fields: []fieldDef{{Name: "X", Type: "uint32", CName: "x"}}},
			"Holder":     {VkName: "VkHolder", Fields: []fieldDef{{Name: "P", Type: "*Member", CName: "p"}}},
			"Member":     {VkName: "VkMember", Fields: []fieldDef{{Name: "X", Type: "uint32", CName: "x"}}},
		},
	}
	e.reg.Types.Type = []xtype{{Category: "define", InnerXML: "#define <name>VK_HEADER_VERSION</name> 366"}}
	e.computeGuards()
	for vk, want := range map[string]string{
		"VkHolder":     "(defined(VK_EXT_a)) || (defined(VK_EXT_b))",
		"VkNewNameKHR": "(defined(VK_EXT_old)) && VK_HEADER_VERSION >= 366",
		"VkMember":     "((defined(VK_EXT_a)) || (defined(VK_EXT_b))) && VK_HEADER_VERSION >= 366",
	} {
		if got := e.guard[vk]; got != want {
			t.Errorf("%s: guard %q, want %q", vk, got, want)
		}
	}
}
