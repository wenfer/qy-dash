//go:build !windows

package agent

import (
	"fmt"
	"os"
	"syscall"
)

// AcquireProcessLock attempts to lock a pid file to prevent multiple agent instances from running.
// Returns a release function and an error if another instance is already running.
func AcquireProcessLock() (func(), error) {
	name := agentServiceName()
	paths := []string{
		fmt.Sprintf("/run/%s.lock", name),
		fmt.Sprintf("/var/run/%s.lock", name),
		fmt.Sprintf("/tmp/%s.lock", name),
	}
	var lockFile *os.File
	var err error

	for _, p := range paths {
		lockFile, err = os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0600)
		if err == nil {
			break
		}
	}
	if lockFile == nil {
		return func() {}, nil // If no path is writable, proceed without lock
	}

	err = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		_ = lockFile.Close()
		return nil, fmt.Errorf("已有另一个 %s 实例正在运行，禁止多实例同时运行", name)
	}

	// Write current PID
	_ = lockFile.Truncate(0)
	_, _ = lockFile.Seek(0, 0)
	_, _ = fmt.Fprintf(lockFile, "%d\n", os.Getpid())

	release := func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}
	return release, nil
}
