//go:build windows

package regular

import "os"

// openFlags opens a file read-only. Windows has no O_NONBLOCK and no FIFO in the
// POSIX sense, so the unix non-blocking guard has nothing to guard against here;
// Open still refuses anything that is not a regular file.
const openFlags = os.O_RDONLY
