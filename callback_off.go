//go:build !vulkan_callbacks

package vulkan

import (
	"runtime"
	"unsafe"

	"github.com/oozl-ui/ccall"
)

const callbacks = false

// resultFrame is the Frame of a call whose result has more than 32 bits, on its
// caller's stack once this is inlined.
func resultFrame(kinds uint64) *ccall.Frame { return &ccall.Frame{Kinds: kinds} }

// keep keeps what a call was given alive until it has returned.
func keep(p unsafe.Pointer) { runtime.KeepAlive(p) }
