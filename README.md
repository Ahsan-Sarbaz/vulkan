# vulkan

A Vulkan 1.4 binding for Go, generated from the Khronos registry and called
through [sarbaz.dev/ccall](https://pkg.go.dev/sarbaz.dev/ccall). No cgo.

- **The whole API.** Core 1.4 plus every extension the registry supports: 841
  commands, 1457 structs and unions, 477 extensions. A new Vulkan release is a
  regeneration, not an edit.
- **Structs are the C structs.** Same field order, padding and size, so a call
  passes an address with no marshalling. A generated test holds every struct and
  union to the real headers: size, alignment and every member offset.
- **Calls allocate nothing.** Every command is one call through a
  `ccall.Frame`, which reaches the runtime's C call path without purego's
  per-call allocation: 24 ns for `CmdSetStencilReference` on an Apple M4 Max,
  against 63 ns and an allocation through purego's `SyscallN`.
- **No C toolchain.** `CGO_ENABLED=0` builds and cross-compiles work.

```sh
go get sarbaz.dev/vulkan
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

`Load` tries `$VULKAN_LIBRARY` first. After it, Linux has `libvulkan.so.1`, then
`libvulkan.so`, and Windows `vulkan-1.dll`, then the one in `$VULKAN_SDK\Bin`.
On macOS it looks for `libvulkan.1.dylib` in `$VULKAN_SDK/lib`, by bare name, in
the app bundle's `Frameworks`, in `/usr/local/lib` and in `/opt/homebrew/lib`,
then for MoltenVK on its own in the same places. It returns the name it opened.
On Windows the bare `vulkan-1.dll` goes through the DLL search order, which
looks in the program's own directory before the system's, so set
`VULKAN_LIBRARY` to a full path to pin it.

A windowing library that already loaded Vulkan, such as GLFW, can hand its own
`vkGetInstanceProcAddr` to `Init` instead of calling `Load`.

`Supported` and `MustSupport` report what has resolved so far. `MissingBelow`
looks only at the levels initialised so far, so asking it after each `Init` call
checks that tier. Calling an entry point that did not resolve panics naming it.

The entry points are package state, so they serve one instance at a time. The
first device resolves straight to its driver through `vkGetDeviceProcAddr`. A
second device switches every device-level entry point to the loader's
trampolines, which dispatch on the handle and so serve all devices, at the cost
of one indirection a call. A device destroyed with `DestroyDevice` gives up its
place, so replacing your one device -- after a device loss, say -- keeps the
direct path.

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
- A union is opaque storage with one accessor per member:
  `v.Float32()[0] = 1` on a `ClearColorValue`.
- A bitfield is an accessor pair, since Go has none:
  `inst.SetMask(0xFF)`, `inst.Mask()` on an `AccelerationStructureInstanceKHR`.
- Platform types keep their ABI: an `xcb_window_t` is `uint32`, an `HWND` is
  `unsafe.Pointer`, an `LPCWSTR` is `*uint16`, and a pointer to an opaque
  struct such as `xcb_connection_t*` or `ANativeWindow*` is `unsafe.Pointer`.
- Video-codec enums that structs embed by value (`StdVideoH264ProfileIdc` and
  the like) are `int32` types. Their values come from the Vulkan Video
  headers, which the registry does not include; the codec parameter structs
  are reached through `unsafe.Pointer`.

## Pointer rules

This is not cgo, so cgo's pointer checks do not run. The generated wrappers keep
every pointer argument alive for the length of the call, and everything it
points to with it. What they cannot know about is a pointer Vulkan keeps after
the call returns, such as the `PUserData` of a debug messenger or of allocation
callbacks. Keep what that points to outside the Go heap, or pin it with
`runtime.Pinner`, for as long as Vulkan may use it.

A Go function Vulkan calls, such as a debug messenger written in Go, runs on
the stack of the goroutine that made the Vulkan call, while that call is still
in progress. If the callback grows that stack, the stack moves, and the call's
result and any out-parameter on that stack are lost: they are written to
memory the goroutine no longer uses. Keep such a callback small, and hand any
real work to another goroutine.

## Performance

The same Vulkan call made through this binding, hand-written cgo, purego's
public API and the other Go Vulkan bindings, against one MoltenVK device on an
Apple M4 Max. Nanoseconds a call, median of ten runs, allocations in brackets
where there are any. Each binding is used as its documentation says, so a row
includes what it takes to get a usable Go value back.

| call | this | cgo, typed | cgo, `void*` | goki | go-vk | vkngwrapper loader | vkngwrapper | purego `SyscallN` | purego `RegisterFunc` |
|---|---|---|---|---|---|---|---|---|---|
| `CmdSetStencilReference` | 24.2 | 21.3 | 21.3 | 23.2 | 29.7 | 24.4 | 26.5 | 63.4 (1) | 166 (4) |
| `CmdSetScissor`, one rect | 26.7 | 24.0 | 32.4 | 562 (8) | 35.4 | 27.5 | 40.1 | 66.5 (1) | 189 (4) |
| `GetDeviceQueue` | 21.6 | 20.2 | 29.4 | 30.2 | 31.8 | 30.9 | 39.4 (1) | 63.9 (1) | 187 (4) |
| `GetPhysicalDeviceProperties` | 30.0 | | 37.5 | 1127 (9) | 514 (5) | 32.6 | 237 (5) | 70.0 (1) | 159 (2) |
| `CreateBuffer` + `DestroyBuffer` | 70.3 | | 110 (2) | 284 (4) | 88.1 | 123 (2) | 138 (2) | | 439 (10) |

What it shows:

- A bare call costs 1 to 3 ns more than the cheapest cgo can do: the fixed
  argument block, which every call zeroes and ccall's trampoline loads whole.
- cgo checks every `unsafe.Pointer` argument at run time, and that check costs
  more than that, so against cgo as a binding over Go memory writes it -- the
  `void*` column -- every call with a pointer comes out ahead. cgo also moves
  what such a pointer addresses to the heap; this binding does not.
- Nothing here allocates. Bindings with their own Go struct layouts convert on
  every call, and on a struct or a slice that is 8 to 38 times the call.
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

amd64 and arm64 on Linux, Windows and macOS. FreeBSD does not build with
`CGO_ENABLED=0`: purego v0.11.3's fakecgo, which sarbaz.dev/ccall imports there,
fails to compile under Go 1.27 with `//go:cgo_export_dynamic environ only
allowed in cgo-generated code`.

Two platforms are left out. GGP (Stadia) types are defined only in an
unpublished SDK, so their sizes cannot be checked, and SCI belongs to Vulkan SC.

## Regenerating

```sh
go generate ./...                    # regenerate from the vendored vk.xml
go run ./internal/cmd/vkgen -fetch   # fetch the latest registry, then regenerate
go test -tags vklayout .             # check every layout and bitfield against the SDK headers
```

The layout check needs cgo and the Vulkan SDK headers, on Linux or macOS
(`CGO_CFLAGS=-I...` if they are not in a default include path). Each struct is
compiled under its extension's spec version, so an SDK older than the registry
skips what it has never heard of and says how many it skipped. Every platform's
structs are checked on any machine: the window-system types are declared to C
with the same sizes this binding gives them.

## License

MIT, see [LICENSE](LICENSE).

`internal/cmd/vkgen/vk.xml` is the Vulkan API Registry, Copyright 2015-2026 The
Khronos Group Inc., licensed `Apache-2.0 OR MIT` and used here under MIT. Its
notice is in the file's header.
