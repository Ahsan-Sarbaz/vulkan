//go:build vulkan_callbacks

package vulkan

import (
	"runtime"
	"unsafe"

	"github.com/oozl-ui/ccall"
)

const callbacks = true

// resultFrame is the Frame of a call whose result has more than 32 bits, on the
// heap, where a callback that moves the goroutine's stack does not move it.
//
//go:noinline
func resultFrame(kinds uint64) *ccall.Frame { return &ccall.Frame{Kinds: kinds} }

var (
	never bool
	//lint:ignore U1000 it is there to be written, for the compiler to see
	leaked unsafe.Pointer
)

// keep keeps what a call was given alive until it has returned. The store that
// never runs has every pointer a call takes escape, so the compiler puts what
// its callers point one at on the heap, and what that points to with it.
func keep(p unsafe.Pointer) {
	if never {
		leaked = p
	}
	runtime.KeepAlive(p)
}
