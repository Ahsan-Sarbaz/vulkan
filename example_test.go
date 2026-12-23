package vulkan_test

import (
	"fmt"
	"log"
	"slices"
	"unsafe"

	"github.com/oozl-ui/vulkan"
)

// From nothing to a device and its queue, on every system.
func Example() {
	if _, err := vulkan.Load(); err != nil {
		log.Fatal(err)
	}
	has := func(list []vulkan.ExtensionProperties, name string) bool {
		return slices.ContainsFunc(list, func(e vulkan.ExtensionProperties) bool {
			return vulkan.GoStr(&e.ExtensionName[0]) == name
		})
	}

	// The instance. MoltenVK is listed only to a program that asks for drivers
	// that are not all of Vulkan.
	var n uint32
	vulkan.EnumerateInstanceExtensionProperties(nil, &n, nil)
	available := make([]vulkan.ExtensionProperties, n)
	vulkan.EnumerateInstanceExtensionProperties(nil, &n, unsafe.SliceData(available))
	var extensions []string
	var flags vulkan.InstanceCreateFlags
	if has(available, vulkan.KHR_PORTABILITY_ENUMERATION_EXTENSION_NAME) {
		extensions = append(extensions, vulkan.KHR_PORTABILITY_ENUMERATION_EXTENSION_NAME)
		flags = vulkan.INSTANCE_CREATE_ENUMERATE_PORTABILITY_BIT_KHR
	}
	var instance vulkan.Instance
	if r := vulkan.CreateInstance(&vulkan.InstanceCreateInfo{
		SType: vulkan.STRUCTURE_TYPE_INSTANCE_CREATE_INFO,
		Flags: flags,
		PApplicationInfo: &vulkan.ApplicationInfo{
			SType:            vulkan.STRUCTURE_TYPE_APPLICATION_INFO,
			PApplicationName: vulkan.Str("example"),
			ApiVersion:       vulkan.API_VERSION_1_3,
		},
		EnabledExtensionCount:   uint32(len(extensions)),
		PpEnabledExtensionNames: vulkan.Strs(extensions...),
	}, nil, &instance); r != vulkan.SUCCESS {
		log.Fatal("vkCreateInstance: ", r)
	}
	vulkan.InitInstance(instance)
	defer vulkan.DestroyInstance(instance, nil)

	// The first device, and a queue family of it that draws.
	n = 1
	var gpu vulkan.PhysicalDevice
	if r := vulkan.EnumeratePhysicalDevices(instance, &n, &gpu); n == 0 {
		log.Fatal("no Vulkan device: ", r)
	}
	var props vulkan.PhysicalDeviceProperties
	vulkan.GetPhysicalDeviceProperties(gpu, &props)
	vulkan.GetPhysicalDeviceQueueFamilyProperties(gpu, &n, nil)
	families := make([]vulkan.QueueFamilyProperties, n)
	vulkan.GetPhysicalDeviceQueueFamilyProperties(gpu, &n, unsafe.SliceData(families))
	family := slices.IndexFunc(families, func(f vulkan.QueueFamilyProperties) bool {
		return f.QueueFlags&vulkan.QUEUE_GRAPHICS_BIT != 0
	})
	if family < 0 {
		log.Fatal("no queue family that draws")
	}

	vulkan.EnumerateDeviceExtensionProperties(gpu, nil, &n, nil)
	available = make([]vulkan.ExtensionProperties, n)
	vulkan.EnumerateDeviceExtensionProperties(gpu, nil, &n, unsafe.SliceData(available))
	extensions = nil
	if has(available, vulkan.KHR_PORTABILITY_SUBSET_EXTENSION_NAME) {
		extensions = append(extensions, vulkan.KHR_PORTABILITY_SUBSET_EXTENSION_NAME)
	}
	priority := float32(1)
	var device vulkan.Device
	if r := vulkan.CreateDevice(gpu, &vulkan.DeviceCreateInfo{
		SType:                vulkan.STRUCTURE_TYPE_DEVICE_CREATE_INFO,
		QueueCreateInfoCount: 1,
		PQueueCreateInfos: &vulkan.DeviceQueueCreateInfo{
			SType:            vulkan.STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO,
			QueueFamilyIndex: uint32(family),
			QueueCount:       1,
			PQueuePriorities: &priority,
		},
		EnabledExtensionCount:   uint32(len(extensions)),
		PpEnabledExtensionNames: vulkan.Strs(extensions...),
	}, nil, &device); r != vulkan.SUCCESS {
		log.Fatal("vkCreateDevice: ", r)
	}
	vulkan.InitDevice(device)
	defer vulkan.DestroyDevice(device, nil)
	if missing := vulkan.MissingBelow(1.1); len(missing) > 0 {
		log.Fatal("the driver lacks ", missing)
	}

	var queue vulkan.Queue
	vulkan.GetDeviceQueue(device, uint32(family), 0, &queue)
	fmt.Println(vulkan.GoStr(&props.DeviceName[0]), "is ready:", queue != 0)
}
