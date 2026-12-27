//go:build !windows && !darwin

package menu

import "unsafe"

func setNative(id string, items []Item) error { return ErrUnsupported }

func attachNative(handle unsafe.Pointer, items []Item) error { return ErrUnsupported }

func removeNative() {}
