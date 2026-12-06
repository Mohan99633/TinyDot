//go:build linux

package hardware

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func augment(p *Profile, storage string) {
	cpu, err := os.ReadFile("/proc/cpuinfo")
	if err == nil {
		for _, line := range strings.Split(string(cpu), "\n") {
			key, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			switch strings.TrimSpace(key) {
			case "model name", "Hardware":
				if p.CPUModel == "" {
					p.CPUModel = strings.TrimSpace(value)
				}
			case "flags", "Features":
				if p.InstructionSets == nil {
					for _, flag := range strings.Fields(value) {
						switch flag {
						case "sse4_2", "avx", "avx2", "avx512f", "fma", "asimd", "neon", "sve", "sve2":
							p.InstructionSets = append(p.InstructionSets, flag)
						}
					}
				}
			}
		}
	}
	var disk syscall.Statfs_t
	for {
		if err := syscall.Statfs(storage, &disk); err == nil {
			p.DiskTotal = disk.Blocks * uint64(disk.Bsize)
			free := disk.Bavail * uint64(disk.Bsize)
			p.DiskAvailable = &free
			break
		}
		parent := filepath.Dir(storage)
		if parent == storage {
			break
		}
		storage = parent
	}
	for _, pattern := range []string{"/dev/nvidia[0-9]*", "/dev/dri/renderD*", "/dev/accel/accel*", "/dev/kfd"} {
		if devices, _ := filepath.Glob(pattern); len(devices) > 0 {
			p.AcceleratorStatus = "Device nodes detected; acceleration unverified"
			return
		}
	}
	p.AcceleratorStatus = "No accelerator device nodes detected"
}

func readMemory(p *Profile) {
	if in, err := os.Open("/proc/meminfo"); err == nil {
		scanner := bufio.NewScanner(in)
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) < 2 {
				continue
			}
			kib, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				continue
			}
			bytes := kib * 1024
			switch fields[0] {
			case "MemTotal:":
				p.MemoryTotal = bytes
			case "MemAvailable:":
				p.MemoryAvailable = &bytes
			}
		}
		in.Close()
	}
	applyMemoryLimits(p)
}

func applyMemoryLimits(p *Profile) {
	groups, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(groups), "\n") {
		group, ok := strings.CutPrefix(line, "0::")
		if !ok {
			continue
		}
		root := "/sys/fs/cgroup"
		for dir := filepath.Join(root, filepath.Clean("/"+group)); strings.HasPrefix(dir, root); dir = filepath.Dir(dir) {
			limit, ok := counter(filepath.Join(dir, "memory.max"))
			if ok {
				if p.MemoryTotal == 0 || limit < p.MemoryTotal {
					p.MemoryTotal = limit
				}
				if used, ok := counter(filepath.Join(dir, "memory.current")); ok {
					free := limit - min(used, limit)
					if p.MemoryAvailable == nil || free < *p.MemoryAvailable {
						p.MemoryAvailable = &free
					}
				}
			}
			if dir == root {
				break
			}
		}
	}
}

func counter(path string) (uint64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	return value, err == nil
}
