module sarbaz.dev/vulkan/benchmarks

go 1.27.0

require (
	github.com/bbredesen/go-vk v1.3.290-0.3.3
	github.com/ebitengine/purego v0.11.3
	github.com/goki/vulkan v1.0.8
	github.com/vkngwrapper/core/v3 v3.1.7
	sarbaz.dev/vulkan v0.0.0
)

require (
	github.com/CannibalVox/cgoparam v1.1.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	golang.org/x/sys v0.37.0 // indirect
	sarbaz.dev/ccall v0.1.0 // indirect
)

replace sarbaz.dev/vulkan => ../

replace sarbaz.dev/ccall => ../../ccall
