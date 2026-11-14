package harness

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var ErrZipSlipDetected = errors.New("zip-slip path traversal attack detected")

// ExtractPluginArchive unpacks a plugin zip archive into destDir with strict Zip-Slip protection.
// If any file entry attempts to escape destDir, extraction is aborted immediately and an error is returned.
func ExtractPluginArchive(zipBytes []byte, destDir string) error {
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return fmt.Errorf("invalid zip archive: %w", err)
	}

	for _, f := range zr.File {
		targetPath := filepath.Clean(filepath.Join(destDir, f.Name))
		if !strings.HasPrefix(targetPath, cleanDest) && targetPath != filepath.Clean(destDir) {
			return fmt.Errorf("%w: file %q resolves to %q outside destination %s", ErrZipSlipDetected, f.Name, targetPath, destDir)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return err
		}

		rc, err := f.Open()
		if err != nil {
			return err
		}

		outFile, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			_ = rc.Close()
			return err
		}

		_, copyErr := io.Copy(outFile, rc)
		_ = rc.Close()
		_ = outFile.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

// PluginZipBuilder creates in-memory plugin zip archives for testing.
type PluginZipBuilder struct {
	ID                  string
	Name                string
	Version             string
	MainBinary          string
	BinaryBytes         []byte
	UIIndexBytes        []byte
	ZipSlipPath         string
	TamperBytes         bool
	CorruptZip          bool
	MissingManifest     bool
	NonExecutableBinary bool
	CustomManifest      map[string]any
	ExtraFiles          map[string][]byte
}

// NewPluginZipBuilder initializes builder for pluginID.
func NewPluginZipBuilder(pluginID string) *PluginZipBuilder {
	return &PluginZipBuilder{
		ID:         pluginID,
		Name:       pluginID,
		Version:    "1.0.0",
		MainBinary: "bin/" + pluginID,
		ExtraFiles: make(map[string][]byte),
	}
}

// WithBinary sets executable content.
func (b *PluginZipBuilder) WithBinary(data []byte) *PluginZipBuilder {
	b.BinaryBytes = data
	return b
}

// WithUIBundle sets ui/index.js ESM content.
func (b *PluginZipBuilder) WithUIBundle(js []byte) *PluginZipBuilder {
	b.UIIndexBytes = js
	return b
}

// WithZipSlip injects a path traversal target (e.g. "../../bin/malicious").
func (b *PluginZipBuilder) WithZipSlip(path string, content []byte) *PluginZipBuilder {
	b.ZipSlipPath = path
	b.ExtraFiles[path] = content
	return b
}

// WithTamperedSHA256 flags builder to append corrupting bytes after hash is calculated.
func (b *PluginZipBuilder) WithTamperedSHA256() *PluginZipBuilder {
	b.TamperBytes = true
	return b
}

// WithCorruptedArchive makes the archive non-valid zip (raw text).
func (b *PluginZipBuilder) WithCorruptedArchive() *PluginZipBuilder {
	b.CorruptZip = true
	return b
}

// WithMissingManifest omits plugin.json.
func (b *PluginZipBuilder) WithMissingManifest() *PluginZipBuilder {
	b.MissingManifest = true
	return b
}

// WithNonExecutableBinary sets binary permission mode to 0644 instead of 0755.
func (b *PluginZipBuilder) WithNonExecutableBinary() *PluginZipBuilder {
	b.NonExecutableBinary = true
	return b
}

// WithCustomManifest overrides manifest fields.
func (b *PluginZipBuilder) WithCustomManifest(m map[string]any) *PluginZipBuilder {
	b.CustomManifest = m
	return b
}

// Build generates the zip bytes and corresponding SHA-256 checksum.
func (b *PluginZipBuilder) Build() ([]byte, string, error) {
	if b.CorruptZip {
		corruptedData := []byte("Not a valid zip archive file contents: hello world corrupted bytes")
		h := sha256.Sum256(corruptedData)
		return corruptedData, hex.EncodeToString(h[:]), nil
	}

	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)

	// 1. Write plugin.json unless explicitly omitted
	if !b.MissingManifest {
		manifest := map[string]any{
			"id":          b.ID,
			"name":        b.Name,
			"version":     b.Version,
			"main":        b.MainBinary,
			"description": "Test plugin archive",
		}
		if len(b.UIIndexBytes) > 0 {
			manifest["ui_entry"] = "ui/index.js"
		}
		if b.CustomManifest != nil {
			for k, v := range b.CustomManifest {
				manifest[k] = v
			}
		}
		manifestData, _ := json.MarshalIndent(manifest, "", "  ")

		f, err := zw.Create("plugin.json")
		if err != nil {
			return nil, "", err
		}
		if _, err := f.Write(manifestData); err != nil {
			return nil, "", err
		}
	}

	// 2. Write Binary
	if len(b.BinaryBytes) > 0 {
		fh := &zip.FileHeader{
			Name:   b.MainBinary,
			Method: zip.Deflate,
		}
		if b.NonExecutableBinary {
			fh.SetMode(0644) // Non-executable
		} else {
			fh.SetMode(0755) // Executable permission
		}
		bw, err := zw.CreateHeader(fh)
		if err != nil {
			return nil, "", err
		}
		if _, err := bw.Write(b.BinaryBytes); err != nil {
			return nil, "", err
		}
	}

	// 3. Write UI Bundle
	if len(b.UIIndexBytes) > 0 {
		uw, err := zw.Create("ui/index.js")
		if err != nil {
			return nil, "", err
		}
		if _, err := uw.Write(b.UIIndexBytes); err != nil {
			return nil, "", err
		}
	}

	// 4. Write Extra / ZipSlip files
	for path, content := range b.ExtraFiles {
		ew, err := zw.Create(path)
		if err != nil {
			return nil, "", err
		}
		if _, err := ew.Write(content); err != nil {
			return nil, "", err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, "", err
	}

	zipData := buf.Bytes()
	hash := sha256.Sum256(zipData)
	shaHex := hex.EncodeToString(hash[:])

	if b.TamperBytes {
		// Corrupt byte after computing original hash
		zipData = append(zipData, 0xFF)
	}

	return zipData, shaHex, nil
}

// ComputeSHA256 returns lowercase hex SHA-256 digest of data.
func ComputeSHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// ComputeFileSHA256 computes hash of a file on disk.
func ComputeFileSHA256(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// Eventually polls condition until true or timeout expires. Eliminates hardcoded time.Sleep.
func Eventually(t *testing.T, condition func() bool, timeout, interval time.Duration, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(interval)
	}
	t.Fatalf("Eventually timed out after %v: %s", timeout, msg)
}

// AssertProcessTerminated verifies an OS process has cleanly exited and is reaped.
func AssertProcessTerminated(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	Eventually(t, func() bool {
		err := syscall.Kill(pid, 0)
		return errors.Is(err, syscall.ESRCH)
	}, timeout, 10*time.Millisecond, fmt.Sprintf("process PID %d did not terminate", pid))
}
