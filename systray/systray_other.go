//go:build android || (!darwin && !windows && !linux && !freebsd && !netbsd)

package systray

import "unsafe"

func set(_ string, _ []byte, _ Config) error { return ErrUnsupported }

func remove() {}

func run(_ string, _ []byte, _ Config) error { return ErrUnsupported }

func stop() {}

func bounds() (x, y, w, h int) { return 0, 0, 0, 0 }

func setMenu(_ string, _ []Item) error { return ErrUnsupported }

func attachMenu(_ unsafe.Pointer, _ []Item) error { return ErrUnsupported }

func removeMenu() {}

func showContextMenu(_ []Item, _, _ int) error { return ErrUnsupported }
