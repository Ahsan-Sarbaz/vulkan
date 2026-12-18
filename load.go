package vulkan

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"sarbaz.dev/ccall"
)

// Load finds the Vulkan loader, opens it and hands its vkGetInstanceProcAddr to
// Init, so the global entry points resolve. It returns the name it opened, as
// it appears in the list below. Check Supported or MissingBelow afterwards, as
// after Init.
//
// $VULKAN_LIBRARY, when set, is tried first. Then:
//
//   - Linux and the other unix systems: libvulkan.so.1, then libvulkan.so.
//   - macOS: libvulkan.1.dylib in $VULKAN_SDK/lib, by its bare name, in the
//     app bundle's Frameworks, in /usr/local/lib and in /opt/homebrew/lib;
//     then libMoltenVK.dylib, a driver with no loader in front of it, in the
//     same places.
//   - Windows: vulkan-1.dll, then $VULKAN_SDK\Bin\vulkan-1.dll.
//
// $VULKAN_SDK counts only when it is an absolute path.
//
// The first library that opens is the one used: if it has no
// vkGetInstanceProcAddr, Load returns an error rather than try the rest. The
// error names every library tried.
//
// On Windows the bare vulkan-1.dll is found through LoadLibrary's default
// search order: the program's own directory, then the system directories, then
// the current directory and PATH. vulkan-1.dll is not one of the KnownDLLs
// Windows always takes from the system directory, so a vulkan-1.dll beside the
// program is loaded ahead of the system's, and where no Vulkan runtime is
// installed, one in the current directory or on PATH is loaded. Set
// VULKAN_LIBRARY to a full path to load a particular one.
//
// The library stays loaded for the life of the program. A program that
// already has a vkGetInstanceProcAddr, from a windowing library such as GLFW,
// passes it to Init instead.
func Load() (string, error) {
	return load(loaderNames(runtime.GOOS, os.Getenv("VULKAN_SDK"), os.Getenv("VULKAN_LIBRARY")))
}

// load opens the first of names that opens and initialises from it. Each is
// opened on its own, so load knows which one it was.
func load(names []string) (string, error) {
	var err error
	for i, name := range names {
		var lib ccall.Library
		if lib, err = ccall.Open(name); err != nil {
			continue
		}
		var gipa uintptr
		if gipa, err = lib.Lookup("vkGetInstanceProcAddr"); err == nil {
			Init(gipa)
			return name, nil
		}
		lib.Close()
		names = names[:i+1]
		break
	}
	return "", fmt.Errorf("vulkan: no Vulkan loader found; tried %s: %w", strings.Join(names, ", "), err)
}

// loaderNames lists the libraries Load tries on goos, in order. lib is
// $VULKAN_LIBRARY and sdk $VULKAN_SDK. Paths are built for goos, not the
// machine running this, so the list for every platform can be tested on any.
//
// On macOS the SDK's loader comes first, since setting VULKAN_SDK asks for it.
// On Windows the bare vulkan-1.dll does, which finds the Vulkan runtime
// installed in the system directory, the one GPU drivers keep current.
func loaderNames(goos, sdk, lib string) []string {
	var names []string
	if lib != "" {
		names = append(names, lib)
	}
	switch goos {
	case "windows":
		names = append(names, "vulkan-1.dll")
		if windowsAbs(sdk) {
			names = append(names, sdk+`\Bin\vulkan-1.dll`)
		}
	case "darwin":
		for _, file := range []string{"libvulkan.1.dylib", "libMoltenVK.dylib"} {
			if strings.HasPrefix(sdk, "/") {
				names = append(names, sdk+"/lib/"+file)
			}
			names = append(names, file, "@executable_path/../Frameworks/"+file,
				"/usr/local/lib/"+file, "/opt/homebrew/lib/"+file)
		}
	default:
		names = append(names, "libvulkan.so.1", "libvulkan.so")
	}
	return names
}

// windowsAbs reports whether p is an absolute Windows path: a drive letter, a
// colon and a separator, or a UNC path's two leading separators. Windows takes
// either slash as a separator.
func windowsAbs(p string) bool {
	sep := func(c byte) bool { return c == '\\' || c == '/' }
	if len(p) >= 2 && sep(p[0]) && sep(p[1]) {
		return true
	}
	return len(p) >= 3 && ('A' <= p[0] && p[0] <= 'Z' || 'a' <= p[0] && p[0] <= 'z') && p[1] == ':' && sep(p[2])
}
