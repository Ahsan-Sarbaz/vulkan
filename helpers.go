package vulkan

import "unsafe"

// API versions, for ApplicationInfo.ApiVersion and to compare
// PhysicalDeviceProperties.ApiVersion with.
const (
	API_VERSION_1_0 uint32 = 1<<22 | 0<<12
	API_VERSION_1_1 uint32 = 1<<22 | 1<<12
	API_VERSION_1_2 uint32 = 1<<22 | 2<<12
	API_VERSION_1_3 uint32 = 1<<22 | 3<<12
	API_VERSION_1_4 uint32 = 1<<22 | 4<<12
)

// MakeAPIVersion is VK_MAKE_API_VERSION. The variant is 0 for Vulkan itself.
func MakeAPIVersion(variant, major, minor, patch uint32) uint32 {
	return variant<<29 | major<<22 | minor<<12 | patch
}

// APIVersionMajor, APIVersionMinor and APIVersionPatch are the parts of a
// version, as VK_API_VERSION_MAJOR and its like give them.
func APIVersionMajor(v uint32) uint32 { return v >> 22 & 0x7f }

func APIVersionMinor(v uint32) uint32 { return v >> 12 & 0x3ff }

func APIVersionPatch(v uint32) uint32 { return v & 0xfff }

// Str is s as a C string, a copy with a NUL after it.
func Str(s string) *byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0]
}

// Strs is an array of C strings, as the lists of layers and extensions want it,
// or nil for none.
func Strs(strs ...string) **byte {
	if len(strs) == 0 {
		return nil
	}
	p := make([]*byte, len(strs))
	for i, s := range strs {
		p[i] = Str(s)
	}
	return &p[0]
}

// GoStr is the C string at p, or "" for nil: GoStr(&props.DeviceName[0]).
func GoStr(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}
