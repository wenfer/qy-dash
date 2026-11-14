package installer

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ValidateZipEntry verifies entry path security before disk extraction.
func ValidateZipEntry(name, destDir string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("%w: empty entry name", ErrSecurityViolation)
	}

	// 1. Reject absolute paths (leading slash or backslash)
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") {
		return "", fmt.Errorf("%w: absolute path %q is forbidden", ErrSecurityViolation, name)
	}

	// 2. Reject Windows drive letters (e.g., C:\)
	if len(name) >= 2 && name[1] == ':' && ((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z')) {
		return "", fmt.Errorf("%w: windows drive letters forbidden in entry %q", ErrSecurityViolation, name)
	}

	// 3. Reject any ".." path segment
	segments := strings.FieldsFunc(name, func(r rune) bool {
		return r == '/' || r == '\\'
	})
	for _, seg := range segments {
		if seg == ".." {
			return "", fmt.Errorf("%w: entry %q contains '..' path segment", ErrSecurityViolation, name)
		}
	}

	// 4. Ensure cleaned path stays strictly within clean destination directory
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	targetPath := filepath.Clean(filepath.Join(destDir, name))
	if !strings.HasPrefix(targetPath, cleanDest) && targetPath != filepath.Clean(destDir) {
		return "", fmt.Errorf("%w: entry %q resolves to %q outside destination %s", ErrSecurityViolation, name, targetPath, destDir)
	}

	return targetPath, nil
}

// ValidateManifest checks all required fields and schema constraints.
func ValidateManifest(m *Manifest) error {
	if m == nil {
		return fmt.Errorf("%w: nil manifest", ErrManifestInvalid)
	}
	if strings.TrimSpace(m.ID) == "" {
		return fmt.Errorf("%w: missing required field: id", ErrManifestInvalid)
	}
	if m.ID == "install" || m.ID == "market" {
		return fmt.Errorf("%w: plugin id %q is reserved for system control endpoints", ErrManifestInvalid, m.ID)
	}
	if !validPluginID.MatchString(m.ID) {
		return fmt.Errorf("%w: invalid plugin id %q (must match ^[a-zA-Z0-9_-]+$)", ErrManifestInvalid, m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("%w: missing required field: name", ErrManifestInvalid)
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("%w: missing required field: version", ErrManifestInvalid)
	}

	mainBin := m.GetMain()
	if strings.TrimSpace(mainBin) == "" {
		return fmt.Errorf("%w: missing required field: main", ErrManifestInvalid)
	}
	if filepath.IsAbs(mainBin) || strings.HasPrefix(mainBin, "/") || strings.Contains(mainBin, "..") {
		return fmt.Errorf("%w: main binary path %q must be a relative path within plugin", ErrManifestInvalid, mainBin)
	}

	return nil
}

// LoadManifest reads and parses plugin.json from a disk directory.
func LoadManifest(dir string) (*Manifest, []byte, error) {
	manifestPath := filepath.Join(dir, "plugin.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, ErrManifestMissing
		}
		return nil, nil, err
	}

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrManifestInvalid, err)
	}
	if err := ValidateManifest(&m); err != nil {
		return nil, nil, err
	}
	return &m, data, nil
}

// UnpackZipReader extracts a zip archive to destDir enforcing:
// 1. Two-pass inspection (Pass 1 verifies all paths and sizes; Pass 2 extracts).
// 2. Path containment (Zip Slip prevention).
// 3. Decompression bomb limits (file size and total uncompressed bytes).
// 4. Executable permissions (0755 for main binary and bin/* files).
// 5. plugin.json presence and validity.
func UnpackZipReader(zr *zip.Reader, destDir string, opts UnpackOptions) (*Manifest, []byte, error) {
	if opts.MaxFileSize == 0 {
		opts = DefaultUnpackOptions()
	}

	cleanDest := filepath.Clean(destDir)
	var totalUncompressed int64
	var manifestFound bool
	var manifestData []byte

	if len(zr.File) > opts.MaxFiles {
		return nil, nil, fmt.Errorf("zip archive contains %d files, exceeding limit of %d", len(zr.File), opts.MaxFiles)
	}

	// ==========================================
	// Pass 1: Security Inspection & Pre-Validation
	// ==========================================
	for _, f := range zr.File {
		targetPath, err := ValidateZipEntry(f.Name, cleanDest)
		if err != nil {
			return nil, nil, err
		}

		// Check uncompressed size
		if f.UncompressedSize64 > uint64(opts.MaxFileSize) {
			return nil, nil, fmt.Errorf("%w: file %s uncompressed size (%d) exceeds max file size limit (%d)", ErrSecurityViolation, f.Name, f.UncompressedSize64, opts.MaxFileSize)
		}
		totalUncompressed += int64(f.UncompressedSize64)
		if totalUncompressed > opts.MaxTotalBytes {
			return nil, nil, fmt.Errorf("%w: archive total uncompressed size (%d) exceeds max limit (%d)", ErrSecurityViolation, totalUncompressed, opts.MaxTotalBytes)
		}

		// Inspect symlink targets inside archive
		if f.Mode()&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return nil, nil, err
			}
			linkTargetBytes, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return nil, nil, err
			}
			linkTarget := string(linkTargetBytes)
			if filepath.IsAbs(linkTarget) || strings.HasPrefix(linkTarget, "/") || strings.HasPrefix(linkTarget, "\\") {
				return nil, nil, fmt.Errorf("%w: symlink %q targets absolute path %q", ErrSecurityViolation, f.Name, linkTarget)
			}
			resolvedLink := filepath.Clean(filepath.Join(filepath.Dir(targetPath), linkTarget))
			if !strings.HasPrefix(resolvedLink, cleanDest+string(os.PathSeparator)) && resolvedLink != cleanDest {
				return nil, nil, fmt.Errorf("%w: symlink %q resolves outside destination: %s", ErrSecurityViolation, f.Name, resolvedLink)
			}
		}

		// Detect root manifest
		if f.Name == "plugin.json" {
			manifestFound = true
			rc, err := f.Open()
			if err != nil {
				return nil, nil, fmt.Errorf("failed to open plugin.json: %w", err)
			}
			manifestData, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return nil, nil, fmt.Errorf("failed to read plugin.json: %w", err)
			}
		}
	}

	if !manifestFound {
		return nil, nil, ErrManifestMissing
	}

	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrManifestInvalid, err)
	}
	if err := ValidateManifest(&manifest); err != nil {
		return nil, nil, err
	}

	mainBinary := manifest.GetMain()

	// ==========================================
	// Pass 2: Controlled Extraction & Permissions
	// ==========================================
	var totalExtracted int64

	for _, f := range zr.File {
		targetPath, _ := ValidateZipEntry(f.Name, cleanDest)

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return nil, nil, err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return nil, nil, err
		}

		// Handle symlink creation
		if f.Mode()&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return nil, nil, err
			}
			linkTarget, _ := io.ReadAll(rc)
			_ = rc.Close()
			_ = os.Remove(targetPath)
			if err := os.Symlink(string(linkTarget), targetPath); err != nil {
				return nil, nil, err
			}
			continue
		}

		// Regular file extraction
		rc, err := f.Open()
		if err != nil {
			return nil, nil, err
		}

		// Enforce executable permissions:
		// If entry matches mainBinary or resides under bin/, force 0755 (-rwxr-xr-x).
		mode := f.Mode()
		isBinary := f.Name == mainBinary || strings.HasPrefix(f.Name, "bin/") || strings.HasPrefix(f.Name, "./bin/")
		if isBinary {
			mode = 0755
		} else if mode&0111 != 0 {
			mode = 0755
		} else {
			mode = 0644
		}

		outFile, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return nil, nil, err
		}

		// Cumulative decompression bomb protection:
		// 1. Ensure cumulative bytes extracted across all entries does not exceed opts.MaxTotalBytes.
		// 2. Ensure individual entry bytes extracted does not exceed opts.MaxFileSize.
		remainingTotal := opts.MaxTotalBytes - totalExtracted
		if remainingTotal <= 0 {
			_ = rc.Close()
			_ = outFile.Close()
			return nil, nil, fmt.Errorf("%w: extracted size exceeded limit of %d bytes", ErrSecurityViolation, opts.MaxTotalBytes)
		}

		limit := opts.MaxFileSize
		if remainingTotal < limit {
			limit = remainingTotal
		}

		lr := io.LimitReader(rc, limit)
		written, copyErr := io.Copy(outFile, lr)
		if copyErr != nil {
			_ = rc.Close()
			_ = outFile.Close()
			if errors.Is(copyErr, zip.ErrFormat) || errors.Is(copyErr, zip.ErrChecksum) {
				return nil, nil, fmt.Errorf("%w: zip decompression error: %w", ErrSecurityViolation, copyErr)
			}
			return nil, nil, copyErr
		}

		// Check if entry had excess uncompressed bytes beyond limit
		var checkBuf [1]byte
		n, readErr := rc.Read(checkBuf[:])
		_ = rc.Close()
		_ = outFile.Close()

		if n > 0 || (readErr != nil && readErr != io.EOF && (errors.Is(readErr, zip.ErrFormat) || errors.Is(readErr, zip.ErrChecksum))) {
			if limit < opts.MaxFileSize {
				return nil, nil, fmt.Errorf("%w: extracted size exceeded limit of %d bytes", ErrSecurityViolation, opts.MaxTotalBytes)
			}
			return nil, nil, fmt.Errorf("%w: entry %s exceeded max file size %d", ErrSecurityViolation, f.Name, opts.MaxFileSize)
		}

		totalExtracted += written
		if totalExtracted > opts.MaxTotalBytes {
			return nil, nil, fmt.Errorf("%w: extracted size exceeded limit of %d bytes", ErrSecurityViolation, opts.MaxTotalBytes)
		}

		// Explicit chmod to ensure executable bit is applied across all OS filesystems
		if isBinary {
			_ = os.Chmod(targetPath, 0755)
		}
	}

	// Verify main executable binary exists after extraction
	targetMain := filepath.Join(cleanDest, mainBinary)
	if fi, err := os.Stat(targetMain); err != nil || fi.IsDir() {
		return nil, nil, fmt.Errorf("%w: %s", ErrBinaryNotFound, targetMain)
	}
	_ = os.Chmod(targetMain, 0755)

	return &manifest, manifestData, nil
}

// UnpackZipBytes unpacks an in-memory zip byte slice.
func UnpackZipBytes(zipBytes []byte, destDir string, opts UnpackOptions) (*Manifest, []byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid zip archive: %w", err)
	}
	return UnpackZipReader(zr, destDir, opts)
}

// UnpackZipFile unpacks a zip file from disk.
func UnpackZipFile(zipPath, destDir string, opts UnpackOptions) (*Manifest, []byte, error) {
	f, err := os.Open(zipPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}

	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		return nil, nil, fmt.Errorf("invalid zip archive: %w", err)
	}
	return UnpackZipReader(zr, destDir, opts)
}
