//go:build !windows && !darwin && (!linux || android)

package shortcut

func register(h Hotkey, handler func()) (func(), error) {
	return nil, ErrUnsupported
}
