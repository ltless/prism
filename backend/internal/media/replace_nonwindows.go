//go:build !windows

package media

import "os"

func replaceFile(tmpPath, dstPath string) error {
	return os.Rename(tmpPath, dstPath)
}
