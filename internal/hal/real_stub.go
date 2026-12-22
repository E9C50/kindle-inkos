//go:build !linux

package hal

import "fmt"

func OpenRealSystem(_ int) (*System, error) {
	return nil, fmt.Errorf("real Kindle framebuffer HAL is only supported on Linux ARM; use -sim on Windows/macOS")
}
