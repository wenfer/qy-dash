package agent

import (
	"io"
)

// PTY defines the interface for interacting with a pseudo-terminal or shell process
type PTY interface {
	io.Reader
	io.Writer
	io.Closer
	SetWinsize(cols, rows int) error
}
