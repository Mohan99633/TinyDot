package hardware

import (
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"
)

func TestInspectAccelerators(t *testing.T) {
	characterDevice := fs.ModeDevice | fs.ModeCharDevice | 0o660
	root := fstest.MapFS{
		"dev/nvidia0":                            {Mode: characterDevice},
		"dev/nvidia1":                            {Mode: 0o660},
		"dev/nvidiactl":                          {Mode: characterDevice},
		"dev/kfd":                                {Mode: characterDevice},
		"dev/dri/card0":                          {Mode: characterDevice},
		"dev/dri/renderD128":                     {Mode: characterDevice},
		"dev/dri/renderDoops":                    {Mode: characterDevice},
		"dev/accel/accel0":                       {Mode: characterDevice},
		"sys/class/drm/renderD128/device/vendor": {Data: []byte("0x1002\n")},
		"sys/class/drm/renderD128/device/driver": {Mode: fs.ModeSymlink, Data: []byte("../../drivers/amdgpu")},
	}
	devices, status := inspectAccelerators(root)
	want := []AcceleratorDevice{
		{Path: "/dev/kfd", Kind: "amd-kfd", Vendor: "AMD"},
		{Path: "/dev/nvidia0", Kind: "nvidia-gpu", Vendor: "NVIDIA"},
		{Path: "/dev/dri/renderD128", Kind: "drm-render", Vendor: "AMD", Driver: "amdgpu"},
		{Path: "/dev/accel/accel0", Kind: "linux-accel"},
	}
	if status != "Device nodes detected; acceleration unverified" || !reflect.DeepEqual(devices, want) {
		t.Fatalf("inspectAccelerators = (%+v, %q), want unverified devices %+v", devices, status, want)
	}
}

func TestInspectAcceleratorsWithoutDeviceNodes(t *testing.T) {
	for _, test := range []struct {
		name string
		root fstest.MapFS
		want string
	}{
		{"CPU only", fstest.MapFS{"dev/dri/renderD128": {Mode: 0o660}}, "No accelerator device nodes detected"},
		{"inaccessible directory", fstest.MapFS{"dev/dri": {Mode: 0o660}}, "Accelerator device nodes could not be fully inspected"},
	} {
		t.Run(test.name, func(t *testing.T) {
			devices, status := inspectAccelerators(test.root)
			if len(devices) != 0 || status != test.want {
				t.Fatalf("inspectAccelerators = (%+v, %q), want no devices and %q", devices, status, test.want)
			}
		})
	}
}
