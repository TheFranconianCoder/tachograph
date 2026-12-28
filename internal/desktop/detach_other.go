//go:build !linux

package desktop

func DetachFromTerminal(bool) bool { return false }
