package vulkan

import (
	"runtime"
	"testing"
)

// With a real loader and driver: an instance, a device with no extension, and
// Supported saying of every device command what the driver says of it. It skips
// where there is no driver; CI has Mesa's, which runs on the CPU.
func TestRealDevice(t *testing.T) {
	saveLoader(t)
	name, err := Load()
	if err != nil {
		t.Skip(err)
	}
	app := ApplicationInfo{SType: STRUCTURE_TYPE_APPLICATION_INFO, ApiVersion: API_VERSION_1_1}
	ci := InstanceCreateInfo{SType: STRUCTURE_TYPE_INSTANCE_CREATE_INFO, PApplicationInfo: &app}
	if runtime.GOOS == "darwin" {
		// MoltenVK is not all of Vulkan, and is not listed unless asked for.
		ci.Flags = INSTANCE_CREATE_ENUMERATE_PORTABILITY_BIT_KHR
		ci.EnabledExtensionCount, ci.PpEnabledExtensionNames = 1, Strs(KHR_PORTABILITY_ENUMERATION_EXTENSION_NAME)
	}
	var inst Instance
	if r := CreateInstance(&ci, nil, &inst); r != SUCCESS {
		t.Skipf("%s: CreateInstance: %v", name, r)
	}
	InitInstance(inst)
	defer DestroyInstance(inst, nil)
	n := uint32(1)
	var pd PhysicalDevice
	if r := EnumeratePhysicalDevices(inst, &n, &pd); r != SUCCESS && r != INCOMPLETE || n == 0 {
		t.Skipf("%s: no device: %v", name, r)
	}
	var props PhysicalDeviceProperties
	GetPhysicalDeviceProperties(pd, &props)
	priority := float32(1)
	queue := DeviceQueueCreateInfo{SType: STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO, QueueCount: 1, PQueuePriorities: &priority}
	var dev Device
	if r := CreateDevice(pd, &DeviceCreateInfo{SType: STRUCTURE_TYPE_DEVICE_CREATE_INFO, QueueCreateInfoCount: 1, PQueueCreateInfos: &queue}, nil, &dev); r != SUCCESS {
		t.Fatalf("CreateDevice: %v", r)
	}
	absent := InitDevice(dev)
	t.Logf("%s: %s, version %d.%d, without %d commands", name, GoStr(&props.DeviceName[0]),
		APIVersionMajor(props.ApiVersion), APIVersionMinor(props.ApiVersion), len(absent))
	wrong := 0
	for _, e := range procs {
		if e.level != levelDevice {
			continue
		}
		if has := GetDeviceProcAddr(dev, Str(e.name)) != 0; Supported(e.name) != has {
			if wrong++; wrong < 5 {
				t.Errorf("%s: Supported says %v and the driver %v", e.name, Supported(e.name), has)
			}
		}
	}
	if missing := MissingBelow(1.0); wrong > 0 || len(missing) > 0 {
		t.Errorf("%d commands are wrong, and of version 1.0 it lacks %v", wrong, missing)
	}
	if len(absent) == 0 {
		t.Error("a device with no extension enabled lacks nothing")
	}
	var queueHandle Queue
	GetDeviceQueue(dev, 0, 0, &queueHandle)
	if r := DeviceWaitIdle(dev); r != SUCCESS || queueHandle == 0 {
		t.Errorf("queue %#x, DeviceWaitIdle %v", queueHandle, r)
	}
	DestroyDevice(dev, nil)
}
