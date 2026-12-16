package hardware

import (
	"errors"
	"io/fs"
	"path"
	"strconv"
	"strings"
)

func inspectAccelerators(root fs.FS) ([]AcceleratorDevice, string) {
	var devices []AcceleratorDevice
	var incomplete bool
	for _, directory := range []string{"dev", "dev/dri", "dev/accel"} {
		entries, err := fs.ReadDir(root, directory)
		if err != nil {
			incomplete = incomplete || !errors.Is(err, fs.ErrNotExist)
			continue
		}
		for _, entry := range entries {
			device, sysfs := acceleratorInterface(directory, entry.Name())
			if device.Kind == "" {
				continue
			}
			info, err := fs.Stat(root, device.Path[1:])
			if err != nil {
				incomplete = true
				continue
			}
			if info.Mode()&fs.ModeCharDevice == 0 {
				continue
			}
			if sysfs != "" {
				vendor, _ := fs.ReadFile(root, sysfs+"/vendor")
				device.Vendor = acceleratorVendor(string(vendor))
				if driver, err := fs.ReadLink(root, sysfs+"/driver"); err == nil {
					device.Driver = path.Base(driver)
				}
			}
			devices = append(devices, device)
		}
	}
	switch {
	case len(devices) > 0:
		return devices, "Device nodes detected; acceleration unverified"
	case incomplete:
		return nil, "Accelerator device nodes could not be fully inspected"
	default:
		return nil, "No accelerator device nodes detected"
	}
}

func acceleratorInterface(directory, name string) (AcceleratorDevice, string) {
	node := "/" + directory + "/" + name
	switch {
	case directory == "dev" && numberedDevice(name, "nvidia"):
		return AcceleratorDevice{Path: node, Kind: "nvidia-gpu", Vendor: "NVIDIA"}, ""
	case directory == "dev" && name == "kfd":
		return AcceleratorDevice{Path: node, Kind: "amd-kfd", Vendor: "AMD"}, ""
	case directory == "dev/dri" && numberedDevice(name, "renderD"):
		return AcceleratorDevice{Path: node, Kind: "drm-render"}, "sys/class/drm/" + name + "/device"
	case directory == "dev/accel" && numberedDevice(name, "accel"):
		return AcceleratorDevice{Path: node, Kind: "linux-accel"}, "sys/class/accel/" + name + "/device"
	default:
		return AcceleratorDevice{}, ""
	}
}

func numberedDevice(name, prefix string) bool {
	index, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return false
	}
	_, err := strconv.ParseUint(index, 10, 32)
	return err == nil
}

func acceleratorVendor(raw string) string {
	switch strings.TrimSpace(raw) {
	case "0x1002":
		return "AMD"
	case "0x10de":
		return "NVIDIA"
	case "0x8086":
		return "Intel"
	default:
		return ""
	}
}
