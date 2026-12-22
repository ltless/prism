package media

// ReplaceFile atomically replaces dstPath with tmpPath. Unlike a bare
// os.Rename it behaves consistently across platforms: on Windows os.Rename
// fails when dstPath already exists, while POSIX renames overwrite it.
func ReplaceFile(tmpPath, dstPath string) error {
	return replaceFile(tmpPath, dstPath)
}
