//go:build !windows && !linux && !darwin

package workbench

func nativeParentImage(int) string { return "" }
