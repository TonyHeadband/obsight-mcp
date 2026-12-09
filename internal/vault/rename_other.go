//go:build !linux

package vault

func moveNoReplace(src, dst string) error { return linkMove(src, dst) }
