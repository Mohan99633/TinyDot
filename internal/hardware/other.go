//go:build !linux

package hardware

func augment(_ *Profile, _ string) {}

func readMemory(_ *Profile) {}
