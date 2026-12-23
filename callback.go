package vulkan

import "github.com/oozl-ui/ccall"

// NewCallback makes a C function pointer of a Go function, for the callback
// members of Vulkan's structs: a debug messenger's PfnUserCallback, or those of
// AllocationCallbacks. It is ccall.NewCallback, which says what fn may be.
//
// It panics in a program built without -tags vulkan_callbacks. Vulkan calls such
// a function in the middle of another call, on the stack of the goroutine that
// made it, and the Go function may move that stack, with every struct and
// out-parameter of the call that is on it. The tag has the compiler put those on
// the heap.
func NewCallback(fn any) uintptr {
	if !callbacks {
		panic("vulkan: a program that hands Vulkan a Go function is built with -tags vulkan_callbacks")
	}
	return ccall.NewCallback(fn)
}
