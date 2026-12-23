// Package vulkan is a Vulkan binding: generated from the Khronos registry
// and called through github.com/oozl-ui/ccall, with no cgo.
//
// A struct here is the C struct: same field order, same padding, same size. So
// passing one is passing its address, with nothing copied and nothing allocated.
// That is the difference from a marshalling binding, where the Go struct is a
// separate shape and every call rebuilds the C one field by field.
//
// Every command is a call through a ccall.Frame, which allocates nothing.
// Vulkan takes no struct by value anywhere in the registry and nothing with
// more than fifteen parameters, so every command fits one.
//
// # Loading
//
// Vulkan dispatches in three tiers and so does this. Init takes the loader's
// vkGetInstanceProcAddr and resolves the entry points that exist before an
// instance does, and Load finds the loader and calls Init with it;
// InitInstance resolves the instance level once CreateInstance has returned;
// InitDevice resolves the device level through vkGetDeviceProcAddr, which is
// worth doing rather than keeping the instance answers, because those go
// through the loader's dispatch trampoline on every call.
//
//	vulkan.Load() // or vulkan.Init(procAddr)
//	vulkan.InitInstance(instance)
//	vulkan.InitDevice(device)
//
// An entry point that did not resolve panics naming it when called. Check with
// Supported, MustSupport or MissingBelow at startup.
//
// The entry points are package state, so they serve one instance at a time: a
// later InitInstance replaces the earlier one's. Devices are different, since a
// program may well open two. The first InitDevice resolves straight to that
// device's driver; a second, different device switches every device-level entry
// point to the loader's trampolines, which dispatch on the handle passed and so
// serve every device, at the cost of one indirection a call. Destroying the
// directly resolved device through DestroyDevice releases it, so a program that
// destroys its one device before it opens another -- after a device loss, say --
// resolves the new one directly too.
//
// So nothing else of this package may run while Load, Init, InitInstance,
// InitDevice, DestroyDevice or DestroyInstance does, but Supported.
//
// # Layout
//
// Every struct here has to match the C one exactly, and a mismatch is silent
// corruption rather than a compile error. layout_test.go is generated alongside
// and checks all of them against the real headers; it is behind the vklayout
// tag because it needs cgo and the Vulkan SDK, which nothing else here does.
//
//	go test -tags vklayout .
//
//go:generate go run ./internal/cmd/vkgen
package vulkan

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// The dispatch tiers, in resolution order.
const (
	levelGlobal uint8 = iota
	levelInstance
	levelDevice
)

var (
	getInstanceProcAddr uintptr
	getDeviceProcAddr   uintptr
	// instance is kept because vkGetInstanceProcAddr answers for almost
	// nothing with a null instance: only the global entry points. Every later
	// lookup, including the one for vkGetDeviceProcAddr itself, needs it.
	instance uintptr
	// device is the one device whose entry points resolved directly, or
	// shared once a second device made them trampolines.
	device uintptr
	// supported is whether each of procs may be called: for a device's, on every
	// device. Atomic, so that asking never breaks beside an Init.
	supported [len(procs)]atomic.Bool
	// initialised records which levels have been resolved at least once, so
	// MissingBelow asks only about tiers that have had their chance.
	initialised [3]bool
)

// shared marks device-level entry points resolved through the loader's
// trampolines, which serve any device.
const shared = ^uintptr(0)

// procIndex finds a command in procs by its C name.
var procIndex = sync.OnceValue(func() map[string]int {
	m := make(map[string]int, len(procs))
	for i := range procs {
		m[procs[i].name] = i
	}
	return m
})

// Init records the loader's vkGetInstanceProcAddr and resolves the entry points
// that do not need an instance. It returns the names of any that did not. With 0
// that is all of them, and nothing is supported any more.
func Init(procAddr uintptr) []string {
	getInstanceProcAddr, instance, device = procAddr, 0, 0
	forget(levelInstance)
	forget(levelDevice)
	return resolve(levelGlobal, 0)
}

// InitInstance resolves the instance-level entry points and returns the names of
// those the instance does not have. Call it once CreateInstance has returned.
// Nothing of the device level is supported until the next InitDevice.
func InitInstance(inst Instance) []string {
	instance, device = uintptr(inst), 0
	forget(levelDevice)
	return resolve(levelInstance, instance)
}

// InitDevice resolves the device-level entry points through vkGetDeviceProcAddr,
// so they skip the loader's trampoline, and returns the names of those the
// device does not have, most often because their extension is not enabled.
// Called again for a second device, it switches them all to the trampolines; see
// the package documentation.
func InitDevice(dev Device) []string {
	d := uintptr(dev)
	getDeviceProcAddr = lookupInstance(instance, "vkGetDeviceProcAddr")
	if device == 0 || device == d {
		device = d
	} else {
		device = shared
	}
	return resolve(levelDevice, d)
}

// forgetDevice is what DestroyDevice calls: a destroyed device no longer holds
// the directly resolved entry points, so the next InitDevice may take them.
func forgetDevice(d uintptr) {
	if d != 0 && device == d {
		device = 0
		forget(levelDevice)
	}
}

// forgetInstance is what DestroyInstance calls.
func forgetInstance(inst uintptr) {
	if inst != 0 && instance == inst {
		instance = 0
		forget(levelInstance)
		forget(levelDevice)
	}
}

// forget has nothing of a level count as supported. The entry points stay: what
// is left of an older instance or device may still have to be destroyed.
func forget(level uint8) {
	initialised[level] = false
	for i := range procs {
		if procs[i].level == level {
			supported[i].Store(false)
		}
	}
}

func resolve(level uint8, handle uintptr) []string {
	first := !initialised[level]
	initialised[level] = true
	var absent []string
	for i := range procs {
		e := &procs[i]
		if e.level != level {
			continue
		}
		var p uintptr
		if level == levelDevice {
			p = lookupDevice(handle, e.name)
		} else {
			p = lookupInstance(handle, e.name)
		}
		has := p != 0
		if !has {
			absent = append(absent, e.name)
		}
		if level == levelDevice && device == shared {
			// The trampoline serves every device that has the function, and
			// jumps to address zero for one that has not. So it stays callable
			// if any has it, and is supported if all do.
			if has || *e.p != 0 {
				p = lookupInstance(instance, e.name)
			}
			has = has && (first || supported[i].Load())
		}
		*e.p = p
		supported[i].Store(has)
	}
	slices.Sort(absent)
	return absent
}

func lookupInstance(instance uintptr, name string) uintptr {
	return lookup(getInstanceProcAddr, instance, name)
}

// lookupDevice is the device's own answer. The instance's is no substitute: a
// loader answers that for every device command it has heard of, with a
// trampoline that jumps to address zero where the device has no such function.
func lookupDevice(device uintptr, name string) uintptr {
	return lookup(getDeviceProcAddr, device, name)
}

func lookup(procAddr, handle uintptr, name string) uintptr {
	if procAddr == 0 {
		return 0
	}
	b := Str(name)
	p := resultFrame(0).Call2(procAddr, handle, uintptr(unsafe.Pointer(b)))
	runtime.KeepAlive(b)
	return p
}

// MissingBelow returns every entry point introduced at or below a core Vulkan
// version that is not supported, among the levels initialised so far, sorted.
// Empty means the driver has all of it. Asked after each of Init, InitInstance
// and InitDevice, it checks that tier.
//
// This is the check a program wants. An extension entry point that did not
// resolve is normal -- the instance simply did not enable that extension -- so
// those are never counted, and only what a version actually promises is.
//
// It says what can be called, not what may be: a program may use a core version
// only if both the instance's APIVersion and the device's
// PhysicalDeviceProperties.ApiVersion reach it.
func MissingBelow(version float64) []string {
	var absent []string
	for i, e := range procs {
		if e.ver > 0 && e.ver <= version && initialised[e.level] && !supported[i].Load() {
			absent = append(absent, e.name)
		}
	}
	slices.Sort(absent)
	return absent
}

// Supported reports whether an entry point has resolved, and for one of the
// device level whether every device initialised so far has it. The name is the C
// one: Supported("vkCreateDevice"), not "CreateDevice". A name this package does
// not know, or one whose level has not been initialised yet, is false.
func Supported(name string) bool {
	i, ok := procIndex()[name]
	return ok && supported[i].Load()
}

// MustSupport returns an error naming every entry point that is not Supported,
// so a program can fail at startup rather than panic mid-frame.
func MustSupport(names ...string) error {
	var absent []string
	for _, n := range names {
		if !Supported(n) {
			absent = append(absent, n)
		}
	}
	if len(absent) == 0 {
		return nil
	}
	return fmt.Errorf("vulkan: this driver has no %s", strings.Join(absent, ", "))
}

// unresolved is what a generated wrapper calls in place of an entry point that
// is still zero. Out of line, so the check costs each call one compare.
//
//go:noinline
func unresolved(name string) {
	panic("vulkan: " + name + " did not resolve; check Supported or MustSupport before calling it")
}

// ptr turns a returned address, which never was a Go pointer, into an
// unsafe.Pointer. The indirection keeps go vet's unsafeptr check quiet, which
// cannot tell this case from the one it protects against. vkgen writes a call
// to it for a command that returns a pointer, of which the registry has none.
//
//lint:ignore U1000 the wrapper vkgen writes for a command returning a pointer calls it.
func ptr(u uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&u)) }
