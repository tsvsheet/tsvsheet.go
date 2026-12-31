//go:build !windows

package regular

import (
	"os"
	"syscall"
)

// openFlags opens a file read-only and NON-BLOCKING. The non-blocking bit is the
// whole point: a blocking open of a FIFO parks until a writer appears, which
// would hang the program, and a stop signal does not interrupt it. With
// O_NONBLOCK the open returns immediately and Open refuses the file on its mode.
const openFlags = os.O_RDONLY | syscall.O_NONBLOCK
