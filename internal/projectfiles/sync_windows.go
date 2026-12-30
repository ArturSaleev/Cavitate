package projectfiles

import "os"

// Windows does not support Sync on directory handles opened by os.Open.
// Each payload itself is flushed before its SQL reference can commit.
func syncParents(_ *os.Root, _ string) error { return nil }
