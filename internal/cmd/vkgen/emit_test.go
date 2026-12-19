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
	if err := e.computeGuards(); err != nil {
		t.Fatal(err)
	}
	return e
}

// firstMacro is the macro a guard alternative tests first: its feature's or
// extension's.
var firstMacro = regexp.MustCompile(`defined\((VK_\w+)\)`)

// alternatives splits a guard at its top-level ||, which anyOf puts between
// one condition per <require>; a depends expression's || is parenthesized.
func alternatives(g string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(g); i++ {
		switch g[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '|':
			if depth == 0 && strings.HasPrefix(g[i:], "||") {
				out = append(out, strings.TrimSpace(g[start:i]))
				start = i + 2
				i++
			}
		}
	}
	return append(out, strings.TrimSpace(g[start:]))
}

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
			// The fallback checks a struct only against headers as new as the
			// registry, so one landing here is skipped by every older SDK.
			t.Errorf("%s: no <require> names it, so it falls back to %q", sd.VkName, g)
			continue
		}
		macros := map[string]bool{}
		for _, alt := range alternatives(g) {
			m := firstMacro.FindStringSubmatch(alt)
			if m == nil {
				t.Errorf("%s: guard alternative %q names no feature or extension", sd.VkName, alt)
				continue
			}
			if !requires[sd.VkName][m[1]] {
				t.Errorf("%s: guarded on %s, whose <require> does not name it", sd.VkName, m[1])
			}
			macros[m[1]] = true
		}
		if len(macros) != len(requires[sd.VkName]) {
			t.Errorf("%s: guard %q names %d features and extensions, %d require it",
				sd.VkName, g, len(macros), len(requires[sd.VkName]))
		}
	}
	for vk, want := range map[string]string{
		"VkCopyMemoryIndirectCommandKHR": "defined(VK_KHR_copy_memory_indirect) && ",
		// A depends= block is guarded on its dependency too.
		"VkAttachmentSampleCountInfoAMD": "defined(VK_AMD_mixed_attachment_samples) && ",
	} {
		if g := e.guard[vk]; !strings.HasPrefix(g, want) {
			t.Errorf("%s: guard %q, want it to start %q", vk, g, want)
		}
	}
	if g := e.guard["VkAttachmentSampleCountInfoAMD"]; !strings.HasSuffix(g, " && (defined(VK_VERSION_1_3) || defined(VK_KHR_dynamic_rendering))") {
		t.Errorf("VkAttachmentSampleCountInfoAMD: guard %q does not require dynamic rendering", g)
	}
}

func TestDependsGuard(t *testing.T) {
	for expr, want := range map[string]string{
		"VK_VERSION_1_1": "defined(VK_VERSION_1_1)",
		"VK_VERSION_1_3,VK_KHR_dynamic_rendering": "defined(VK_VERSION_1_3) || defined(VK_KHR_dynamic_rendering)",
		"VK_EXT_a+(VK_VERSION_1_3,VK_KHR_b)":      "defined(VK_EXT_a) && (defined(VK_VERSION_1_3) || defined(VK_KHR_b))",
		"VkPhysicalDeviceFoo::bar,VK_EXT_a":       "1 || defined(VK_EXT_a)",
	} {
		if got, err := dependsGuard(expr); err != nil || got != want {
			t.Errorf("dependsGuard(%q) = %q, %v; want %q", expr, got, err, want)
		}
	}
	for _, expr := range []string{"VK_A,VK_B+VK_C", "(VK_A", "VK_A)", "feature"} {
		if got, err := dependsGuard(expr); err == nil {
			t.Errorf("dependsGuard(%q) = %q, want an error", expr, got)
		}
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
	// Without a VK_HEADER_VERSION the fallback would be ">= 0", true of every
	// header, so it is an error.
	if err := e.computeGuards(); err == nil {
		t.Error("no VK_HEADER_VERSION in the registry, and no error")
	}
	e.reg.Types.Type = []xtype{{Category: "define", InnerXML: "#define <name>VK_HEADER_VERSION</name> 366"}}
	if err := e.computeGuards(); err != nil {
		t.Fatal(err)
	}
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
