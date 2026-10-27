//go:build windows

package agent

// AcquireProcessLock is a no-op on Windows systems.
func AcquireProcessLock() (func(), error) {
	return func() {}, nil
}
