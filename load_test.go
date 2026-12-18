package vulkan

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"sarbaz.dev/ccall"
)

// saveLoader restores every entry point and the loader's state when the test
// ends, so neither a fake loader nor a real one leaks into other tests.
func saveLoader(t *testing.T) {
	ptrs := make([]uintptr, len(procs))
	for i, e := range procs {
		ptrs[i] = *e.p
	}
	gipa, gdpa, inst, dev := getInstanceProcAddr, getDeviceProcAddr, instance, device
	res, levels := resolved, initialised
	resolved, initialised = map[string]bool{}, [3]bool{}
	t.Cleanup(func() {
		for i, e := range procs {
			*e.p = ptrs[i]
		}
		getInstanceProcAddr, getDeviceProcAddr, instance, device = gipa, gdpa, inst, dev
		resolved, initialised = res, levels
	})
}

// The names Load tries, in order. VULKAN_LIBRARY comes first, and VULKAN_SDK
// counts only when it is an absolute path by the target's own rules.
func TestLoaderNames(t *testing.T) {
	darwinSDK := []string{
		"/sdk/lib/libvulkan.1.dylib",
		"libvulkan.1.dylib",
		"@executable_path/../Frameworks/libvulkan.1.dylib",
		"/usr/local/lib/libvulkan.1.dylib",
		"/opt/homebrew/lib/libvulkan.1.dylib",
		"/sdk/lib/libMoltenVK.dylib",
		"libMoltenVK.dylib",
		"@executable_path/../Frameworks/libMoltenVK.dylib",
		"/usr/local/lib/libMoltenVK.dylib",
		"/opt/homebrew/lib/libMoltenVK.dylib",
	}
	darwin := slices.DeleteFunc(slices.Clone(darwinSDK), func(n string) bool { return strings.HasPrefix(n, "/sdk/") })
	linux := []string{"libvulkan.so.1", "libvulkan.so"}
	for _, tc := range []struct {
		goos, sdk, lib string
		want           []string
	}{
		{"linux", "", "", linux},
		{"linux", "/sdk", "", linux},
		{"freebsd", "/sdk", "", linux},
		{"darwin", "/sdk", "", darwinSDK},
		{"darwin", "", "", darwin},
		{"darwin", "sdk/rel", "", darwin},
		{"darwin", `C:\sdk`, "", darwin},
		{"windows", `C:\sdk`, "", []string{"vulkan-1.dll", `C:\sdk\Bin\vulkan-1.dll`}},
		{"windows", `C:/sdk`, "", []string{"vulkan-1.dll", `C:/sdk\Bin\vulkan-1.dll`}},
		{"windows", `\\host\sdk`, "", []string{"vulkan-1.dll", `\\host\sdk\Bin\vulkan-1.dll`}},
		{"windows", "", "", []string{"vulkan-1.dll"}},
		{"windows", `sdk\rel`, "", []string{"vulkan-1.dll"}},
		{"windows", `\sdk`, "", []string{"vulkan-1.dll"}},
		{"windows", `C:sdk`, "", []string{"vulkan-1.dll"}},
		{"windows", "/sdk", "", []string{"vulkan-1.dll"}},
		{"linux", "", "/x/libvk.so", append([]string{"/x/libvk.so"}, linux...)},
		{"darwin", "/sdk", "/x/libvk.so", append([]string{"/x/libvk.so"}, darwinSDK...)},
		{"windows", `C:\sdk`, "/x/libvk.so", []string{"/x/libvk.so", "vulkan-1.dll", `C:\sdk\Bin\vulkan-1.dll`}},
	} {
		if got := loaderNames(tc.goos, tc.sdk, tc.lib); !slices.Equal(got, tc.want) {
			t.Errorf("loaderNames(%q, %q, %q) =\n\t%q\nwant\n\t%q", tc.goos, tc.sdk, tc.lib, got, tc.want)
		}
	}
}

// Load opens the loader this machine has and resolves the global entry points
// through it. It is skipped only where none of the names Load tries opens.
// That check's handle is closed first, so Load searches as a program would:
// macOS matches a bare name against a library already loaded.
func TestLoad(t *testing.T) {
	names := loaderNames(runtime.GOOS, os.Getenv("VULKAN_SDK"), os.Getenv("VULKAN_LIBRARY"))
	lib, err := ccall.Open(names...)
	if err != nil {
		t.Skipf("no Vulkan loader on this machine: %v", err)
	}
	lib.Close()
	saveLoader(t)

	name, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	t.Logf("Load opened %s", name)
	if !slices.Contains(names, name) {
		t.Errorf("Load() = %q, not one of the names it tries: %q", name, names)
	}
	if !Supported("vkCreateInstance") {
		t.Errorf("Load() = %q, and vkCreateInstance did not resolve", name)
	}
}

// When nothing opens, the error names every library tried, in order, and then
// the last one's own error.
func TestLoadNamesEveryLibraryTried(t *testing.T) {
	saveLoader(t)
	name, err := load([]string{"no-such-vulkan-a", "no-such-vulkan-b"})
	if err == nil {
		t.Fatalf("load(no-such-vulkan-a, no-such-vulkan-b) = %q, want an error", name)
	}
	const prefix = "vulkan: no Vulkan loader found; tried no-such-vulkan-a, no-such-vulkan-b: "
	if msg := err.Error(); !strings.HasPrefix(msg, prefix) || len(msg) == len(prefix) {
		t.Errorf("load error = %q, want %q and the last library's error", msg, prefix)
	}
}

// VULKAN_LIBRARY is tried before anything else, and a library that opens
// without vkGetInstanceProcAddr is an error naming it rather than a reason to
// look further. The C library stands in for such a library.
func TestLoadTriesVulkanLibraryFirst(t *testing.T) {
	var libc string
	switch runtime.GOOS {
	case "linux":
		libc = "libc.so.6"
	case "darwin":
		libc = "/usr/lib/libSystem.B.dylib"
	case "windows":
		libc = "kernel32.dll"
	default:
		t.Skipf("no C library known for %s", runtime.GOOS)
	}
	lib, err := ccall.Open(libc)
	if err != nil {
		t.Skipf("the C library does not open here: %v", err)
	}
	lib.Close()
	saveLoader(t)
	t.Setenv("VULKAN_LIBRARY", libc)

	name, err := Load()
	if err == nil {
		t.Fatalf("Load() = %q with VULKAN_LIBRARY=%s, want an error", name, libc)
	}
	if msg := err.Error(); !strings.Contains(msg, libc) || !strings.Contains(msg, "vkGetInstanceProcAddr") {
		t.Errorf("Load error = %q, want it to name %s and vkGetInstanceProcAddr", msg, libc)
	}
	if Supported("vkCreateInstance") {
		t.Error("vkCreateInstance resolved though Load failed")
	}
}
