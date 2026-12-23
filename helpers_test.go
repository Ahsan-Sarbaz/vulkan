package vulkan

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/oozl-ui/ccall"
)

func TestHelpers(t *testing.T) {
	if v := MakeAPIVersion(0, 1, 3, 296); v != API_VERSION_1_3|296 || APIVersionMajor(v) != 1 || APIVersionMinor(v) != 3 || APIVersionPatch(v) != 296 {
		t.Errorf("version 1.3.296 is %#x: %d.%d.%d", v, APIVersionMajor(v), APIVersionMinor(v), APIVersionPatch(v))
	}
	for _, s := range []string{"", "a", "a name"} {
		if got := GoStr(Str(s)); got != s {
			t.Errorf("GoStr(Str(%q)) = %q", s, got)
		}
	}
	if GoStr(nil) != "" || Strs() != nil {
		t.Error("nil is not the empty string, or no strings are not nil")
	}
	p := unsafe.Slice(Strs("one", "two"), 2)
	if GoStr(p[0]) != "one" || GoStr(p[1]) != "two" {
		t.Errorf("Strs gives %q and %q", GoStr(p[0]), GoStr(p[1]))
	}
	for r, want := range map[Result]string{SUCCESS: "VK_SUCCESS", ERROR_DEVICE_LOST: "VK_ERROR_DEVICE_LOST", -77: "VkResult(-77)"} {
		if r.String() != want {
			t.Errorf("Result(%d) is %q, want %q", int32(r), r, want)
		}
	}
}

// A Win32 handle is a small number, which Go's runtime takes for a bad pointer
// wherever it finds one in a pointer's place.
func TestHandlesAreNoPointers(t *testing.T) {
	info := &ImportMemoryWin32HandleInfoKHR{Handle: 0x1a4}
	runtime.GC()
	if info.Handle != 0x1a4 {
		t.Error("the handle changed")
	}
}

// A union of pointers holds what it points to: the collector sees it, as it does
// not a pointer in a union that has numbers too.
func TestUnionOfPointersHolds(t *testing.T) {
	freed := make(chan bool, 1)
	var u ResourceDescriptorDataEXT
	func() {
		p := new(ImageDescriptorInfoEXT)
		runtime.AddCleanup(p, func(c chan bool) { c <- true }, freed)
		*u.PImage() = p
	}()
	for range 5 {
		runtime.GC()
	}
	select {
	case <-freed:
		t.Error("what a union points to was collected while the union was there")
	default:
	}
	runtime.KeepAlive(&u)
}

// grow uses n KiB of stack.
//
//go:noinline
func grow(n int) byte {
	var b [1024]byte
	if n > 0 {
		b[0] = grow(n - 1)
	}
	return b[n%len(b)]
}

// A Go function Vulkan calls in the middle of a call may move the goroutine's
// stack. With the tag the call's structs, out-parameters and result are safe
// from that; without it no such function can be made.
func TestCallbacks(t *testing.T) {
	if !callbacks {
		defer func() {
			if recover() == nil {
				t.Error("NewCallback works without the tag vulkan_callbacks")
			}
		}()
		NewCallback(func(uintptr) uintptr { return 0 })
		return
	}
	saveLoader(t)
	pCreateBuffer = ccall.NewCallback(func(dev uintptr, ci *BufferCreateInfo, alloc uintptr, out *Buffer) uintptr {
		size := ci.Size
		grow(64)
		runtime.GC()
		if ci.Size != size || ci.SType != STRUCTURE_TYPE_BUFFER_CREATE_INFO {
			return 1
		}
		*out = Buffer(uintptr(size) + dev)
		return uintptr(uint32(0xffffffff - 3)) // ERROR_DEVICE_LOST
	})
	pGetBufferDeviceAddress = ccall.NewCallback(func(dev uintptr, info *BufferDeviceAddressInfo) uintptr {
		grow(64)
		return uintptr(info.Buffer) | 1<<40
	})
	for i := range 50 {
		done := make(chan bool)
		go func() { // on a stack that is still small
			defer close(done)
			ci := BufferCreateInfo{SType: STRUCTURE_TYPE_BUFFER_CREATE_INFO, Size: DeviceSize(1000 + i)}
			var b Buffer
			if r := CreateBuffer(7, &ci, nil, &b); r != ERROR_DEVICE_LOST || b != Buffer(1007+i) {
				t.Errorf("CreateBuffer gives %v and buffer %d, want %v and %d", r, b, ERROR_DEVICE_LOST, 1007+i)
			}
			info := BufferDeviceAddressInfo{Buffer: Buffer(i)}
			if a := GetBufferDeviceAddress(7, &info); a != DeviceAddress(i)|1<<40 {
				t.Errorf("GetBufferDeviceAddress gives %#x", a)
			}
		}()
		<-done
	}
}
