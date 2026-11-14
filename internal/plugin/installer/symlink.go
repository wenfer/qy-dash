package installer

import (
	"fmt"
	"os"
	"path/filepath"
)

// InstallDevSymlink establishes a live development symbolic link from devSourceDir to pluginsDir/pluginID.
// Enforces:
// 1. Target directory must exist and be a directory.
// 2. plugin.json must exist and validate.
// 3. Main executable binary must exist and receive 0755 permissions.
// 4. Target path in pluginsDir must not conflict.
// 5. Verification with os.Lstat asserting os.ModeSymlink.
func InstallDevSymlink(devSourceDir, pluginsDir string) (*Manifest, []byte, string, error) {
	absSourceDir, err := filepath.Abs(filepath.Clean(devSourceDir))
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}

	fi, err := os.Stat(absSourceDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, "", fmt.Errorf("%w: source directory does not exist: %s", ErrInvalidSource, absSourceDir)
		}
		return nil, nil, "", err
	}
	if !fi.IsDir() {
		return nil, nil, "", fmt.Errorf("%w: source path is not a directory: %s", ErrInvalidSource, absSourceDir)
	}

	// Validate manifest in source directory
	manifest, manifestData, err := LoadManifest(absSourceDir)
	if err != nil {
		return nil, nil, "", err
	}

	// Verify main executable exists in source directory
	binaryPath := filepath.Join(absSourceDir, manifest.GetMain())
	binFi, err := os.Stat(binaryPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, "", fmt.Errorf("%w: binary not found at %s", ErrBinaryNotFound, binaryPath)
		}
		return nil, nil, "", err
	}
	if binFi.IsDir() {
		return nil, nil, "", fmt.Errorf("%w: main binary %s is a directory", ErrBinaryNotFound, binaryPath)
	}

	// Ensure binary has executable permission
	_ = os.Chmod(binaryPath, 0755)

	targetPath := filepath.Join(pluginsDir, manifest.ID)

	// Check if target destination already exists
	if targetFi, err := os.Lstat(targetPath); err == nil {
		if targetFi.Mode()&os.ModeSymlink != 0 {
			// Existing symlink: replace safely
			_ = os.Remove(targetPath)
		} else {
			return nil, nil, "", fmt.Errorf("%w: target directory %s already exists as regular directory", ErrPluginAlreadyExists, targetPath)
		}
	}

	// Create symbolic link
	if err := os.Symlink(absSourceDir, targetPath); err != nil {
		return nil, nil, "", fmt.Errorf("failed to create symlink from %s to %s: %w", absSourceDir, targetPath, err)
	}

	// Verify symlink with Lstat
	verifyFi, err := os.Lstat(targetPath)
	if err != nil || verifyFi.Mode()&os.ModeSymlink == 0 {
		_ = os.Remove(targetPath)
		return nil, nil, "", fmt.Errorf("failed to verify created symlink at %s", targetPath)
	}

	return manifest, manifestData, targetPath, nil
}

// RemoveDevSymlink cleanly removes the symlink file without touching the target developer source directory.
func RemoveDevSymlink(targetPath string) error {
	fi, err := os.Lstat(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("target path %s is not a symbolic link", targetPath)
	}
	return os.Remove(targetPath)
}
