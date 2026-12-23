package vulkan

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/oozl-ui/ccall"
)

// saveLoader restores every entry point and the loader's state when the test
// ends, so neither a fake loader nor a real one leaks into other tests.
func saveLoader(t *testing.T) {
	ptrs := make([]uintptr, len(procs))
	for i, e := range procs {
		ptrs[i] = *e.p
	}
	gipa, gdpa, inst, dev := getInstanceProcAddr, getDeviceProcAddr, instance, device
	levels, had := initialised, [len(procs)]bool{}
	initialised = [3]bool{}
	for i := range supported {
		had[i] = supported[i].Swap(false)
	}
	t.Cleanup(func() {
		for i, e := range procs {
			*e.p = ptrs[i]
		}
		getInstanceProcAddr, getDeviceProcAddr, instance, device = gipa, gdpa, inst, dev
		initialised = levels
		for i := range supported {
			supported[i].Store(had[i])
		}
	})
}

// The names Load tries, in order. VULKAN_LIBRARY, when set, is the only one.
// VULKAN_SDK counts only when it is an absolute path by the target's own rules,
// and on Windows its slashes become backslashes.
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
		{"windows", `C:/sdk`, "", []string{"vulkan-1.dll", `C:\sdk\Bin\vulkan-1.dll`}},
		{"windows", `\\host\sdk`, "", []string{"vulkan-1.dll", `\\host\sdk\Bin\vulkan-1.dll`}},
		{"windows", "//host/share", "", []string{"vulkan-1.dll", `\\host\share\Bin\vulkan-1.dll`}},
		{"windows", "", "", []string{"vulkan-1.dll"}},
		{"windows", `sdk\rel`, "", []string{"vulkan-1.dll"}},
		{"windows", `\sdk`, "", []string{"vulkan-1.dll"}},
		{"windows", `C:sdk`, "", []string{"vulkan-1.dll"}},
		{"windows", "/sdk", "", []string{"vulkan-1.dll"}},
		{"linux", "", "/x/libvk.so", []string{"/x/libvk.so"}},
		{"freebsd", "", "/x/libvk.so", []string{"/x/libvk.so"}},
		{"darwin", "/sdk", "/x/libvk.so", []string{"/x/libvk.so"}},
		{"windows", `C:\sdk`, `D:\x\vk.dll`, []string{`D:\x\vk.dll`}},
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

// VULKAN_LIBRARY, when set, is the only library Load tries. One that does not
// open, or opens without vkGetInstanceProcAddr, is an error naming it alone,
// not a reason to fall back to a loader the machine has. The C library stands
// in for a library without the symbol.
func TestLoadTriesOnlyVulkanLibrary(t *testing.T) {
	libc := map[string]string{
		"linux":   "libc.so.6",
		"darwin":  "/usr/lib/libSystem.B.dylib",
		"windows": "kernel32.dll",
	}[runtime.GOOS]
	missing := filepath.Join(t.TempDir(), "no-such-vulkan")
	for _, tc := range []struct{ name, lib, cause string }{
		{"missing", missing, "ccall: open " + missing + ": "},
		{"no symbol", libc, "ccall: lookup vkGetInstanceProcAddr: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.lib == "" {
				t.Skipf("no C library known for %s", runtime.GOOS)
			}
			if tc.lib == libc {
				lib, err := ccall.Open(libc)
				if err != nil {
					t.Skipf("the C library does not open here: %v", err)
				}
				lib.Close()
			}
			saveLoader(t)
			t.Setenv("VULKAN_LIBRARY", tc.lib)

			name, err := Load()
			if err == nil {
				t.Fatalf("Load() = %q with VULKAN_LIBRARY=%s, want an error", name, tc.lib)
			}
			want := "vulkan: no Vulkan loader found; tried " + tc.lib + ": " + tc.cause
			if msg := err.Error(); !strings.HasPrefix(msg, want) {
				t.Errorf("Load error = %q, want it to start %q", msg, want)
			}
			if Supported("vkCreateInstance") {
				t.Error("vkCreateInstance resolved though Load failed")
			}
		})
	}
}
