//go:build windows

package pixels

// CellSize can't read the pixel size on Windows, so pixels stay off there.
func CellSize() (w, h int) { return 0, 0 }
