package installer

import "errors"

var (
	// ErrSecurityViolation is returned when a Zip Slip, directory traversal, or malicious path is detected.
	// The message contains "zip-slip" to strictly conform with existing E2E assertions.
	ErrSecurityViolation = errors.New("zip-slip path traversal attack detected")

	// ErrChecksumMismatch is returned when downloaded archive hash does not match advertised SHA-256.
	// The message contains "sha256 mismatch" to strictly conform with existing E2E assertions.
	ErrChecksumMismatch = errors.New("sha256 mismatch: package integrity verification failed")

	// ErrManifestMissing is returned when plugin.json does not exist in root of package.
	// The message contains "missing plugin.json" to strictly conform with existing E2E assertions.
	ErrManifestMissing = errors.New("missing plugin.json manifest in archive root")

	// ErrManifestInvalid is returned when plugin.json contains JSON syntax errors or lacks required fields.
	ErrManifestInvalid = errors.New("invalid plugin.json manifest")

	// ErrBinaryNotFound is returned when the declared main binary is missing from the package.
	ErrBinaryNotFound = errors.New("main executable binary not found in plugin")

	// ErrPluginAlreadyExists is returned when attempting to install a plugin with an existing ID.
	ErrPluginAlreadyExists = errors.New("plugin already exists")

	// ErrInvalidSource is returned when a source directory or repository URL is invalid.
	ErrInvalidSource = errors.New("invalid installation source")

	// ErrUnsupportedPlatform is returned when no compatible binary release matches host OS/Arch.
	ErrUnsupportedPlatform = errors.New("no compatible release found for current OS and architecture")
)
