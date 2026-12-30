//go:build unix

package agentfiles

import "syscall"

const nonblockingRead = syscall.O_NONBLOCK
