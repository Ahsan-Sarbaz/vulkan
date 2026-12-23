package vulkan

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/oozl-ui/ccall"
)

// Load finds the Vulkan loader, opens it and hands its vkGetInstanceProcAddr to
// Init, so the global entry points resolve. It returns the name it opened, as
// it appears in the list below. Check Supported or MissingBelow afterwards, as
// after Init.
//
// $VULKAN_LIBRARY, when set, is the only library Load tries: if it does not
// open, or has no vkGetInstanceProcAddr, Load returns an error naming it and
// tries nothing else. Otherwise:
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
// installed, one in the current directory or on PATH is loaded. On macOS dyld
// looks for a bare name in the current directory, so a libvulkan.1.dylib there
// is loaded ahead of those in /usr/local/lib and /opt/homebrew/lib. Set
// VULKAN_LIBRARY to a full path to load that library and no other.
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
// A lib that is set is the whole list: a library asked for by name is not
// swapped for another when it fails to load. On macOS the SDK's loader comes
// first, since setting VULKAN_SDK asks for it. On Windows the bare vulkan-1.dll
// does, which finds the Vulkan runtime installed in the system directory, the
// one GPU drivers keep current. Windows takes either slash as a separator, so
// sdk's slashes become backslashes before it is checked and joined.
func loaderNames(goos, sdk, lib string) []string {
	if lib != "" {
		return []string{lib}
	}
	var names []string
	switch goos {
	case "windows":
		names = append(names, "vulkan-1.dll")
		if sdk = strings.ReplaceAll(sdk, "/", `\`); windowsAbs(sdk) {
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

// windowsAbs reports whether p, its separators backslashes, is an absolute
// Windows path: a drive letter, a colon and a backslash, or a UNC path's two
// leading backslashes.
func windowsAbs(p string) bool {
	if strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && ('A' <= p[0] && p[0] <= 'Z' || 'a' <= p[0] && p[0] <= 'z') && p[1] == ':' && p[2] == '\\'
}
