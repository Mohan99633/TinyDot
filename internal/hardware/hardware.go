package hardware

import (
	"runtime"
)

type Profile struct {
	OS                string   `json:"os"`
	Architecture      string   `json:"architecture"`
	LogicalCPUs       int      `json:"logicalCpus"`
	RuntimeThreads    int      `json:"runtimeThreads"`
	CPUModel          string   `json:"cpuModel,omitempty"`
	InstructionSets   []string `json:"instructionSets,omitempty"`
	MemoryTotal       uint64   `json:"memoryTotal,omitempty"`
	MemoryAvailable   *uint64  `json:"memoryAvailable,omitempty"`
	DiskTotal         uint64   `json:"diskTotal,omitempty"`
	DiskAvailable     *uint64  `json:"diskAvailable,omitempty"`
	AcceleratorStatus string   `json:"acceleratorStatus"`
}

func Detect(storage string) Profile {
	p := Profile{
		OS: runtime.GOOS, Architecture: runtime.GOARCH,
		LogicalCPUs: runtime.NumCPU(), RuntimeThreads: runtime.GOMAXPROCS(0),
		AcceleratorStatus: "Accelerator support unverified",
	}
	augment(&p, storage)
	return p
}
