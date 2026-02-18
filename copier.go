package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// FileKey represents a unique file identifier
type FileKey struct {
	Size    int64
	ModTime int64
	Hash    string
}

// copyFiles copies files using a worker pool
func copyFiles(matches []FileMatch, dest string, preserveStructure bool, stats *Stats, numWorkers int) {
	// Track copied files to avoid duplicates
	copiedFiles := make(map[FileKey]string)
	var mu sync.Mutex

	// Create worker pool
	jobs := make(chan FileMatch, len(matches))
	var wg sync.WaitGroup

	// Start workers
	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for match := range jobs {
				copyFile(match, dest, preserveStructure, stats, copiedFiles, &mu)
			}
		}()
	}

	// Send jobs
	for _, match := range matches {
		jobs <- match
	}
	close(jobs)

	// Wait for completion
	wg.Wait()
}

// copyFile copies a single file
func copyFile(match FileMatch, dest string, preserveStructure bool, stats *Stats, copiedFiles map[FileKey]string, mu *sync.Mutex) {
	// Check if this file is already copied (by size and modtime)
	fileKey := FileKey{
		Size:    match.Size,
		ModTime: match.ModTime.Unix(),
	}

	mu.Lock()
	if _, exists := copiedFiles[fileKey]; exists {
		mu.Unlock()
		// File already copied, skip it
		atomic.AddInt64(&stats.FilesCopied, 1) // Count as processed
		stats.CurrentFile = filepath.Base(match.Path) + " (duplicate skipped)"
		return
	}
	mu.Unlock()

	// Determine destination path
	var destPath string

	if preserveStructure {
		// Preserve relative structure
		destPath = filepath.Join(dest, filepath.Base(match.Path))
	} else {
		// Flatten structure
		destPath = filepath.Join(dest, filepath.Base(match.Path))
	}

	// Handle duplicate filenames (different files with same name)
	destPath = getUniquePath(destPath)

	// Ensure destination directory exists
	destDir := filepath.Dir(destPath)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return
	}

	// Copy file using efficient buffer
	if err := copyFileContents(match.Path, destPath); err != nil {
		return
	}

	// Track this file as copied
	mu.Lock()
	copiedFiles[fileKey] = destPath
	mu.Unlock()

	// Update stats
	atomic.AddInt64(&stats.FilesCopied, 1)
	atomic.AddInt64(&stats.BytesCopied, match.Size)

	// Update current file
	name := filepath.Base(match.Path)
	if len(name) > 40 {
		name = "..." + name[len(name)-37:]
	}
	stats.CurrentFile = name
}

// copyFileContents efficiently copies file contents
func copyFileContents(src, dst string) error {
	sourceFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	destFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer destFile.Close()

	// Use large buffer for faster copying
	buf := make([]byte, 32*1024) // 32KB buffer
	_, err = io.CopyBuffer(destFile, sourceFile, buf)

	if err != nil {
		return err
	}

	// Preserve modification time
	srcInfo, err := sourceFile.Stat()
	if err == nil {
		os.Chtimes(dst, srcInfo.ModTime(), srcInfo.ModTime())
	}

	return destFile.Close()
}

// getUniquePath generates a unique path if file already exists
func getUniquePath(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}

	dir := filepath.Dir(path)
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(filepath.Base(path), ext)

	counter := 1
	for {
		newName := fmt.Sprintf("%s_%d%s", base, counter, ext)
		newPath := filepath.Join(dir, newName)
		if _, err := os.Stat(newPath); os.IsNotExist(err) {
			return newPath
		}
		counter++
	}
}
