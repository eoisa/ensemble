//go:build unix

package main

import "syscall"

// A pipe substituted between Stat and Open must not wait for a writer.
// Verify the descriptor's type and identity before reading any data.
const offlineFileFlags = syscall.O_NONBLOCK
