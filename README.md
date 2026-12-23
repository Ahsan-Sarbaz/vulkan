# vulkan

A Vulkan 1.4 binding for Go, generated from the Khronos registry and called
through [github.com/oozl-ui/ccall](https://pkg.go.dev/github.com/oozl-ui/ccall). No cgo.

- **The whole API.** Core 1.4 plus every extension the registry supports: 841
  commands, 1457 structs and unions, 477 extensions. A new Vulkan release is a
  regeneration, not an edit.
- **Structs are the C structs.** Same field order, padding and size, so a call
  passes an address with no marshalling. A generated test holds every struct and
  union to the real headers: size, alignment and every member offset.
- **Calls allocate nothing.** Every command is one call through a
  `ccall.Frame`, which reaches the runtime's C call path without an
  allocation: 24 ns for `CmdSetStencilReference` on an Apple M4 Max,
  against 66 ns and an allocation through purego's `SyscallN`.
- **No C toolchain.** `CGO_ENABLED=0` builds and cross-compiles work.

```sh
go get github.com/oozl-ui/vulkan
```

## Use

Vulkan dispatches in three tiers, and so does loading. `Load` finds the Vulkan
loader and resolves the entry points that exist before an instance does; then
resolve the instance and device levels once they exist:

```go
if _, err := vulkan.Load(); err != nil {
	return err
}
// ... vulkan.CreateInstance(...)
vulkan.InitInstance(instance)
// ... vulkan.CreateDevice(...)
vulkan.InitDevice(device)
if missing := vulkan.MissingBelow(1.3); len(missing) > 0 {
	return fmt.Errorf("driver lacks %v", missing)
}
```

With `$VULKAN_LIBRARY` unset, `Load` tries `libvulkan.so.1`, then
`libvulkan.so` on Linux, and `vulkan-1.dll`, then the one in `$VULKAN_SDK\Bin`
on Windows. On macOS it looks for `libvulkan.1.dylib` in `$VULKAN_SDK/lib`, by
bare name, in the app bundle's `Frameworks`, in `/usr/local/lib` and in
`/opt/homebrew/lib`, then for MoltenVK on its own in the same places. It returns
the name it opened. A bare name goes through the system's search, which on
Windows looks in the program's own directory before the system's, and on macOS
in the current directory.

Set `$VULKAN_LIBRARY` to a full path to load that library and no other. If it
does not open, or has no `vkGetInstanceProcAddr`, `Load` returns an error naming
it and tries nothing else.

A windowing library that already loaded Vulkan, such as GLFW, can hand its own
`vkGetInstanceProcAddr` to `Init` instead of calling `Load`.

`Supported` and `MustSupport` report what the instance and the device have.
`MissingBelow` looks only at the levels initialised so far, so asking it after
each `Init` call checks that tier. Calling an entry point that did not resolve
panics naming it. What they cannot tell is what a program may use:

- A core version, only if both the instance's `ApiVersion`, which you ask for in
  `ApplicationInfo`, and the device's in `PhysicalDeviceProperties` reach it.
- A command of a device extension that takes a physical device, only if the
  device lists the extension.

On macOS, ask for MoltenVK, which is not all of Vulkan: enable
`VK_KHR_portability_enumeration` and set
`INSTANCE_CREATE_ENUMERATE_PORTABILITY_BIT_KHR`, or `CreateInstance` finds no
driver. Then enable `VK_KHR_portability_subset` on a device that lists it.
[example_test.go](example_test.go) does, from `Load` to a device and its queue.

The entry points are package state, so they serve one instance at a time. The
first device resolves straight to its driver through `vkGetDeviceProcAddr`. A
second device switches every device-level entry point to the loader's
trampolines, which dispatch on the handle and so serve all devices, at the cost
of one indirection a call; `Supported` then says what all of them have. A device
destroyed with `DestroyDevice` gives up its place, so destroying your one device
before you open another -- after a device loss, say -- keeps the direct path.

No other call of this package may run while `Load`, `Init`, `InitInstance`,
`InitDevice`, `DestroyDevice` or `DestroyInstance` does, but `Supported`.

### Shape of the API

- Names drop the `vk` prefix: `vkCreateDevice` is `CreateDevice`,
  `VkDeviceCreateInfo` is `DeviceCreateInfo`, `VK_FORMAT_R8G8B8A8_UNORM` is
  `FORMAT_R8G8B8A8_UNORM`. Members keep their names, capitalised: `PNext`.
- Constants are typed, so a `Format` cannot go where an `ImageLayout` belongs.
- A `FlagBits` type is an alias of its `Flags` type, so bits combine with no
  conversion: `Usage: IMAGE_USAGE_SAMPLED_BIT | IMAGE_USAGE_TRANSFER_DST_BIT`.
- The names a type had before promotion to core are aliases:
  `PhysicalDeviceFeatures2KHR` is `PhysicalDeviceFeatures2`.
- C strings are `*byte` and fixed-size names are `[N]byte`, NUL-terminated.
  `Str` and `Strs` make them of Go strings, and `GoStr(&props.DeviceName[0])`
  reads one.
- `API_VERSION_1_3` and `MakeAPIVersion` stand for the macros of C's headers.
- A `Result` prints as its name, `VK_ERROR_DEVICE_LOST`.
- A union is opaque storage with one accessor per member:
  `v.Float32()[0] = 1` on a `ClearColorValue`.
- A bitfield is an accessor pair, since Go has none:
  `inst.SetMask(0xFF)`, `inst.Mask()` on an `AccelerationStructureInstanceKHR`.
- Platform types keep their ABI: an `xcb_window_t` is `uint32`, an `HWND` or a
  `HANDLE` is `uintptr`, an `LPCWSTR` is `*uint16`, and a pointer to an opaque
  struct such as `xcb_connection_t*` or `ANativeWindow*` is `unsafe.Pointer`.
- Video-codec enums that structs embed by value (`StdVideoH264ProfileIdc` and
  the like) are `int32` types. Their values come from the Vulkan Video
  headers, which the registry does not include; the codec parameter structs
  are reached through `unsafe.Pointer`.

## Pointer rules

This is not cgo, so cgo's pointer checks do not run. The generated wrappers keep
every pointer argument alive for the length of the call, and everything it
points to with it, but for two things they cannot know about:

- **A pointer Vulkan keeps after the call returns**: the `PUserData` of a debug
  messenger or of allocation callbacks, what a deferred host operation is given
  until it completes, and host memory imported with
  `ImportMemoryHostPointerInfoEXT`. Keep what it points to outside the Go heap,
  or pin it with `runtime.Pinner`, for as long as Vulkan may use it.
- **A pointer in a union that also holds numbers**, such as `DescriptorDataEXT`
  or `DeviceOrHostAddressConstKHR`. Go's collector does not see it there. Write
  `runtime.KeepAlive` for what it points to after the call:

  ```go
  addr := &vulkan.DescriptorAddressInfoEXT{ /* ... */ }
  *info.Data.PUniformBuffer() = addr
  vulkan.GetDescriptorEXT(device, &info, size, out)
  runtime.KeepAlive(addr)
  ```

  The accessors that need it say so. A union of pointers alone, such as
  `ResourceDescriptorDataEXT`, needs none.

## Callbacks

**The validation layer needs none.** With `VK_LAYER_KHRONOS_validation` enabled
and no messenger, it prints its messages to stdout. `VK_EXT_layer_settings` with
`debug_action` and `log_filename` sends them to a file.

To have them in Go, build with `-tags vulkan_callbacks`:

```go
info := vulkan.DebugUtilsMessengerCreateInfoEXT{
	SType:           vulkan.STRUCTURE_TYPE_DEBUG_UTILS_MESSENGER_CREATE_INFO_EXT,
	MessageSeverity: vulkan.DEBUG_UTILS_MESSAGE_SEVERITY_ERROR_BIT_EXT | vulkan.DEBUG_UTILS_MESSAGE_SEVERITY_WARNING_BIT_EXT,
	MessageType:     vulkan.DEBUG_UTILS_MESSAGE_TYPE_VALIDATION_BIT_EXT,
	PfnUserCallback: vulkan.NewCallback(func(severity, types uint32, data *vulkan.DebugUtilsMessengerCallbackDataEXT, user uintptr) uintptr {
		log.Print(vulkan.GoStr(data.PMessage))
		return 0
	}),
}
```

Vulkan calls such a function in the middle of another call, on the stack of the
goroutine that made it. Go may move that stack while the function runs, with the
structs and out-parameters of the call on it, and the driver goes on reading and
writing where they were. The tag has the compiler put everything a call is given
on the heap, which does not move. It costs allocations, about 20 ns a call and
more for large structs, so use it where you want the messages and not in a
release. Without the tag `NewCallback` panics, and a callback made any other way
corrupts memory. Allocation callbacks written in Go work under it too.

## Performance

The same Vulkan call made through this binding, hand-written cgo, purego's
public API and the other Go Vulkan bindings, against one MoltenVK device on an
Apple M4 Max. Nanoseconds a call, median of ten runs, allocations in brackets
where there are any. Each binding is used as its documentation says, so a row
includes what it takes to get a usable Go value back.

| call | this | cgo, typed | cgo, `void*` | goki | go-vk | vkngwrapper loader | vkngwrapper | purego `SyscallN` | purego `RegisterFunc` |
|---|---|---|---|---|---|---|---|---|---|
| `CmdSetStencilReference` | 24.2 | 21.4 | 21.4 | 23.4 | 30.1 | 24.2 | 24.9 | 65.9 (1) | 174 (4) |
| `CmdSetScissor`, one rect | 26.7 | 24.3 | 32.8 | 642 (8) | 35.4 | 27.0 | 39.6 | 66.6 (1) | 187 (4) |
| `GetDeviceQueue` | 21.6 | 20.0 | 29.3 | 30.0 | 29.6 | 30.4 | 37.6 (1) | 65.6 (1) | 195 (4) |
| `GetPhysicalDeviceProperties` | 30.0 | | 39.4 | 1210 (9) | 520 (5) | 34.1 | 248 (5) | 74.6 (1) | 163 (2) |
| `CreateBuffer` + `DestroyBuffer` | 70.3 | | 117 (2) | 316 (4) | 91.4 | 130 (2) | 151 (2) | | 463 (10) |

What it shows:

- A bare call costs 1 to 3 ns more than the cheapest cgo can do: the fixed
  argument block, which every call zeroes and ccall's trampoline loads whole.
- cgo checks every `unsafe.Pointer` argument at run time, and that check costs
  more than that, so against cgo as a binding over Go memory writes it -- the
  `void*` column -- every call with a pointer comes out ahead. cgo also moves
  what such a pointer addresses to the heap; this binding does not.
- Nothing here allocates. Bindings with their own Go struct layouts convert on
  every call, and on a struct or a slice that costs up to 40 times the call
  (`GetPhysicalDeviceProperties`).
- The loader's trampolines, which serve a second device, cost about a
  nanosecond a call on this driver.

At ten thousand calls a frame the gap to the cgo floor is about 30 µs. The
driver's own work is usually most of each call.

The code is in [`benchmarks`](benchmarks), a module of its own so that the
bindings it compares against stay out of this one's dependencies. It needs cgo
and the Vulkan headers:

```sh
cd benchmarks
CGO_CFLAGS=-I$VULKAN_SDK/include go test -run '^$' -bench . -count 10
```

`bench_test.go` says what each row is and the settings macOS needs.

### Without cgo

The other Vulkan bindings that build with `CGO_ENABLED=0`, on the same machine
and driver, measured with this binding at v0.2.0:

| call | this | bnema/purego-vulkan | gogpu/wgpu | lukem570/vulkan-go |
|---|---|---|---|---|
| `CmdSetStencilReference` | 29.0 | 36.3 | 69.4 (2) | 74.5 (3) |
| `CmdSetScissor`, one rect | 32.1 | 38.6 | 77.5 (3) | 191 (15) |
| `GetDeviceQueue` | 27.1 | 34.9 | 73.0 (3) | 123 (6) |
| `GetPhysicalDeviceProperties` | 35.0 | 42.6 | 80.4 (3) | 290 (4) |
| `CreateBuffer` + `DestroyBuffer` | 78.3 | 108 (2) | 191 (10) | |

- purego-vulkan calls through its own fork of purego, with fixed-arity calls
  marked `go:uintptrescapes`: what a pointer argument addresses moves to the
  heap. It covers a renderer's subset of the API, without the two dynamic-state
  commands, so those rows call its `Syscall6` directly, as its wrappers do.
- gogpu's Vulkan layer and lukem570/vulkan-go call through goffi, which takes
  the arguments as a slice of pointers. lukem570's objects are destroyed by the
  garbage collector, so it has no create-and-destroy row.
- christerso/vulkan-go and opencl-pure/pureVK bind every command with
  `purego.RegisterFunc`, the last column of the table above. They were not run:
  the first loads only the Linux loader, the second is a compute subset.

These libraries each define the same runtime symbols when cgo is off, so no two
of them link into one program. purego-vulkan and this binding were measured in
separate `CGO_ENABLED=0` programs; gogpu and lukem570 beside this binding with
cgo on, which moves this binding's numbers by about a nanosecond. That code is
not in the repository.

## Platforms

amd64 and arm64 on Linux, Windows and macOS. A program that also uses
[purego](https://github.com/ebitengine/purego) and is built with `CGO_ENABLED=0`
for Linux or macOS needs `-tags ccall_purego`; see
[ccall](https://github.com/oozl-ui/ccall#beside-purego).

Two platforms are left out. GGP (Stadia) types are defined only in an
unpublished SDK, so their sizes cannot be checked, and SCI belongs to Vulkan SC.

## Regenerating

```sh
go generate ./...                    # regenerate from the vendored vk.xml
go run ./internal/cmd/vkgen -fetch   # fetch the latest registry, then regenerate
go run ./internal/check . arm64 > dump.json && \
	python3 internal/check/check.py internal/cmd/vkgen/vk.xml dump.json procs.go
go test -tags vklayout .             # check every layout and bitfield against the SDK headers
```

Khronos takes extensions out of the registry that drivers in use still have: in
1.4.370 it was `VK_KHR_portability_subset`, which MoltenVK needs. So vkgen stops
when a name the package has would go, and lists them; `-drop` lets them go. The
check reads the registry on its own, with no code of vkgen's, and holds every
struct, constant and wrapper to it.

The layout check needs cgo and the Vulkan headers, on Linux or macOS
(`CGO_CFLAGS=-I...` if they are not in a default include path). Every
platform's structs are checked on any machine: the window-system types are
declared to C with the same sizes this binding gives them.

Headers older than the vendored `vk.xml` work, down to a floor. Each struct is
compiled only under a `<require>` that names it: its core version, or its
extension at the registry's spec version, and for an interaction block
(`<require depends=...>`) the dependency too. An older SDK skips what it does
not declare, and the test logs how many structs it skipped. A struct promoted
to a new name waits for the extension that introduced the name, not the one its
old name came from. A struct that no `<require>` names, reached only through an
alias or as a member, would be checked only by headers at least as new as the
registry; the vendored registry has none.

This assumes that a version, or an extension's spec version, fixes the names
its `<require>` lists. The registry keeps no history to check that against, and
it has exceptions: `VkPipelineCacheHeaderVersionOne` joined core 1.0's list in
1.2.184, and 1.3.215 renamed
`VkPhysicalDeviceShaderEarlyAndLateFragmentTestsFeaturesEXT` to its AMD name in
place. Compiled against every Khronos Vulkan-Headers tag from v1.2.131 to
v1.4.372, the check generated from the v1.4.366 registry compiles from v1.2.184
on, except v1.3.214.

The registry does not say at which revision of an extension a struct appeared,
so an SDK with an extension at an older revision skips that extension's structs
unless another `<require>` vouches for them: the logged count is an upper bound
on what the SDK lacks. Generated from the v1.4.366 registry, the check covers
902 structs and skips 555 against Ubuntu 24.04's 1.3.275 headers, and covers
757 and skips 700 against Debian 12's 1.3.239. Headers that match the registry
skip none. CI fetches the Khronos Vulkan-Headers tag of the vendored version,
checks that its `registry/vk.xml` is the vendored one and that nothing is
skipped, and also runs the check against Ubuntu 24.04's own `libvulkan-dev`,
where it has to cover at least 850 structs.

## License

MIT, see [LICENSE](LICENSE).

`internal/cmd/vkgen/vk.xml` is the Vulkan API Registry, Copyright 2015-2026 The
Khronos Group Inc., licensed `Apache-2.0 OR MIT` and used here under MIT. Its
notice is in the file's header.
