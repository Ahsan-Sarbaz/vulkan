package vulkan

import (
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/oozl-ui/ccall"
)

// Fake addresses the fake loader hands out, never called: which one an entry
// point holds says which lookup produced it.
const (
	fromInstance = 0x1000
	fromDevice   = 0x2000
)

func TestSupportedBeforeInit(t *testing.T) {
	saveLoader(t)
	if Supported("vkCreateDevice") {
		t.Error("vkCreateDevice is supported before anything resolved it")
	}
	if Supported("vkNoSuchCommand") {
		t.Error("an unknown name is supported")
	}
	if err := MustSupport("vkNoSuchCommand"); err == nil {
		t.Error("MustSupport accepted an unknown name")
	}
	if missing := MissingBelow(1.0); len(missing) != 0 {
		t.Errorf("MissingBelow(1.0) before any Init asks about levels never initialised: %v", missing)
	}
}

// fakeLoader answers as a real one does: the instance gives a trampoline for
// every command it has heard of, whatever the device has, and the device only
// for what it has. lacks says what device dev has not.
func fakeLoader(lacks func(dev uintptr, name string) bool) uintptr {
	gdpa := ccall.NewCallback(func(dev uintptr, name *byte) uintptr {
		if lacks != nil && lacks(dev, GoStr(name)) {
			return 0
		}
		return fromDevice
	})
	return ccall.NewCallback(func(inst uintptr, name *byte) uintptr {
		switch n := GoStr(name); {
		case n == "vkGetDeviceProcAddr":
			return gdpa
		case inst != 0, n == "vkCreateInstance", n == "vkGetInstanceProcAddr",
			strings.HasPrefix(n, "vkEnumerateInstance"):
			// A null instance answers for the global entry points only.
			return fromInstance
		}
		return 0
	})
}

func TestDeviceDispatch(t *testing.T) {
	saveLoader(t)
	Init(fakeLoader(nil))
	if !Supported("vkCreateInstance") || Supported("vkCreateDevice") {
		t.Fatal("Init resolved the wrong level")
	}
	// Each tier is checked as it is initialised, not failed for the next.
	if missing := MissingBelow(1.0); len(missing) != 0 {
		t.Errorf("MissingBelow(1.0) after Init: %v", missing)
	}
	InitInstance(Instance(0x10))
	if missing := MissingBelow(1.0); len(missing) != 0 {
		t.Errorf("MissingBelow(1.0) after InitInstance: %v", missing)
	}
	InitDevice(Device(0x20))
	if pCmdDraw != fromDevice {
		t.Fatalf("first device: vkCmdDraw = %#x, want the driver's %#x", pCmdDraw, fromDevice)
	}
	if missing := MissingBelow(1.4); len(missing) != 0 {
		t.Errorf("MissingBelow(1.4) after a full init: %v", missing)
	}
	InitDevice(Device(0x20))
	if pCmdDraw != fromDevice {
		t.Fatal("re-initialising the same device left the driver's entry points")
	}
	InitDevice(Device(0x30))
	if pCmdDraw != fromInstance {
		t.Fatalf("second device: vkCmdDraw = %#x, want the loader's trampoline %#x", pCmdDraw, fromInstance)
	}
}

// What the device does not have is not supported, though the instance answers
// for it: that answer jumps to address zero.
func TestDeviceLacks(t *testing.T) {
	saveLoader(t)
	Init(fakeLoader(func(_ uintptr, name string) bool { return name == "vkCmdPipelineBarrier2" }))
	InitInstance(Instance(0x10))
	absent := InitDevice(Device(0x20))
	if len(absent) != 1 || absent[0] != "vkCmdPipelineBarrier2" || Supported("vkCmdPipelineBarrier2") || pCmdPipelineBarrier2 != 0 {
		t.Errorf("without vkCmdPipelineBarrier2 InitDevice gives %v, Supported %v and the entry point %#x",
			absent, Supported("vkCmdPipelineBarrier2"), pCmdPipelineBarrier2)
	}
	if missing := MissingBelow(1.3); len(missing) != 1 {
		t.Errorf("MissingBelow(1.3) = %v, want the one", missing)
	}
	if missing := MissingBelow(1.2); len(missing) != 0 {
		t.Errorf("MissingBelow(1.2) = %v", missing)
	}
	if err := MustSupport("vkCmdDraw", "vkCmdPipelineBarrier2"); err == nil || strings.Contains(err.Error(), "vkCmdDraw") {
		t.Errorf("MustSupport: %v", err)
	}
}

// With devices that have different things, a command that one has stays callable
// and one that all have is supported.
func TestTwoDevicesDiffer(t *testing.T) {
	saveLoader(t)
	Init(fakeLoader(func(dev uintptr, name string) bool {
		return dev == 0x20 && name == "vkCmdDrawMeshTasksEXT" || dev == 0x30 && name == "vkCmdTraceRaysKHR" ||
			name == "vkCmdBeginRendering" || dev == 0x40 && name == "vkCmdDispatch"
	}))
	InitInstance(Instance(0x10))
	InitDevice(Device(0x20))
	if absent := InitDevice(Device(0x30)); !slices.Equal(absent, []string{"vkCmdBeginRendering", "vkCmdTraceRaysKHR"}) {
		t.Errorf("the second device lacks %v", absent)
	}
	if absent := InitDevice(Device(0x40)); !slices.Equal(absent, []string{"vkCmdBeginRendering", "vkCmdDispatch"}) {
		t.Errorf("the third device lacks %v", absent)
	}
	for _, c := range []struct {
		name string
		p    uintptr
		all  bool
		at   uintptr
	}{
		{"vkCmdDraw", pCmdDraw, true, fromInstance},
		{"vkCmdDrawMeshTasksEXT", pCmdDrawMeshTasksEXT, false, fromInstance},
		{"vkCmdTraceRaysKHR", pCmdTraceRaysKHR, false, fromInstance},
		{"vkCmdDispatch", pCmdDispatch, false, fromInstance},
		{"vkCmdBeginRendering", pCmdBeginRendering, false, 0},
	} {
		if Supported(c.name) != c.all || c.p != c.at {
			t.Errorf("%s: Supported %v at %#x, want %v at %#x", c.name, Supported(c.name), c.p, c.all, c.at)
		}
	}
}

// A device replaced rather than added -- the first destroyed, then a new one --
// still resolves directly. That is what recovering from a device loss does. In
// between nothing of the device level counts as supported, nor does it after a
// new instance, and nothing at all after Init with no loader.
func TestReplacedDeviceResolvesDirectly(t *testing.T) {
	saveLoader(t)
	destroyed := uintptr(0)
	destroy := ccall.NewCallback(func(dev, alloc uintptr) uintptr { destroyed = dev; return 0 })

	Init(fakeLoader(nil))
	InitInstance(Instance(0x10))
	InitDevice(Device(0x20))
	pDestroyDevice, pDestroyInstance = destroy, destroy
	DestroyDevice(Device(0x20), nil)
	if destroyed != 0x20 {
		t.Fatalf("DestroyDevice reached C with %#x", destroyed)
	}
	if Supported("vkCmdDraw") || !Supported("vkCreateDevice") {
		t.Error("after DestroyDevice vkCmdDraw is supported, or vkCreateDevice is not")
	}
	InitDevice(Device(0x40))
	if pCmdDraw != fromDevice || !Supported("vkCmdDraw") {
		t.Fatalf("replacement device: vkCmdDraw = %#x, want the driver's %#x", pCmdDraw, fromDevice)
	}
	InitInstance(Instance(0x11))
	if Supported("vkCmdDraw") || pCmdDraw == 0 {
		t.Error("after a new instance the old device's vkCmdDraw is supported, or gone while it may be in use")
	}
	pDestroyInstance = destroy
	DestroyInstance(Instance(0x11), nil)
	if Supported("vkCreateDevice") || !Supported("vkCreateInstance") {
		t.Error("after DestroyInstance vkCreateDevice is supported, or vkCreateInstance is not")
	}
	if absent := Init(0); len(absent) == 0 || Supported("vkCreateInstance") {
		t.Errorf("Init(0) gives %v and leaves vkCreateInstance supported", absent)
	}
}

// Supported may be asked at any time, beside an Init too.
func TestSupportedBesideInit(t *testing.T) {
	saveLoader(t)
	gipa := fakeLoader(nil)
	stop := make(chan bool)
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				Supported("vkCmdDraw")
			}
		}
	})
	for range 20 {
		Init(gipa)
		InitInstance(Instance(0x10))
		InitDevice(Device(0x20))
		InitDevice(Device(0x30))
	}
	close(stop)
	wg.Wait()
}

func TestUnresolvedPanicsNamingIt(t *testing.T) {
	saveLoader(t)
	pCmdDraw = 0
	defer func() {
		r, _ := recover().(string)
		if !strings.Contains(r, "vkCmdDraw") {
			t.Errorf("panic %q does not name vkCmdDraw", r)
		}
	}()
	CmdDraw(0, 3, 1, 0, 0)
}

// A call allocates nothing, with pointer arguments kept alive and a nested
// pointer inside a struct. Pointed at a real C function, which reads none of them.
func TestCallsDoNotAllocate(t *testing.T) {
	if callbacks {
		t.Skip("vulkan_callbacks puts what a call is given on the heap")
	}
	saveLoader(t)
	name, fn := "libc.so.6", "getpid"
	switch runtime.GOOS {
	case "darwin":
		name = "/usr/lib/libSystem.B.dylib"
	case "windows":
		name, fn = "kernel32.dll", "GetCurrentProcessId"
	}
	h, err := ccall.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	noop, err := h.Lookup(fn) // ignores whatever it is passed
	if err != nil {
		t.Fatal(err)
	}
	pCmdSetViewport, pCmdDraw, pCreateInstance = noop, noop, noop
	n := testing.AllocsPerRun(1000, func() {
		vp := [2]Viewport{{Width: 1}, {Height: 2}}
		CmdSetViewport(1, 0, 2, &vp[0])
		CmdDraw(1, 3, 1, 0, 0)
		names := [1]*byte{}
		ci := InstanceCreateInfo{SType: STRUCTURE_TYPE_INSTANCE_CREATE_INFO, PpEnabledExtensionNames: &names[0]}
		var inst Instance
		CreateInstance(&ci, nil, &inst)
	})
	if n != 0 {
		t.Errorf("%v allocations a run, want 0", n)
	}
}
