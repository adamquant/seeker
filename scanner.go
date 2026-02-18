package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// scanPath scans a single path for matching files
func scanPath(root string, extensions map[string]bool, startDate, endDate time.Time,
	minSize, maxSize int64, matchChan chan<- FileMatch, stats *Stats, wg *sync.WaitGroup) {

	defer wg.Done()

	// Fast path: use filepath.WalkDir which is faster than os.ReadDir recursion
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // Skip permission errors
		}

		// Skip hidden directories and system folders
		if d.IsDir() {
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" ||
				name == "vendor" || name == "__pycache__" {
				return filepath.SkipDir
			}
			return nil
		}

		// Update stats
		atomic.AddInt64(&stats.FilesScanned, 1)

		// Check extension
		ext := strings.ToLower(filepath.Ext(path))
		if !extensions[ext] {
			return nil
		}

		// Get file info
		info, err := d.Info()
		if err != nil {
			return nil
		}

		// Update bytes scanned
		atomic.AddInt64(&stats.BytesScanned, info.Size())

		// Check date range
		modTime := info.ModTime()
		if !startDate.IsZero() && modTime.Before(startDate) {
			return nil
		}
		if !endDate.IsZero() && modTime.After(endDate) {
			return nil
		}

		// Check size limits
		if minSize > 0 && info.Size() < minSize {
			return nil
		}
		if maxSize > 0 && info.Size() > maxSize {
			return nil
		}

		// Get underlying file info for deduplication
		stat, ok := info.Sys().(*syscall.Stat_t)
		var dev, inode uint64
		if ok {
			dev = uint64(stat.Dev)
			inode = uint64(stat.Ino)
		}

		// File matches!
		atomic.AddInt64(&stats.FilesFound, 1)
		atomic.AddInt64(&stats.BytesFound, info.Size())

		// Update current file name (truncate if too long)
		name := filepath.Base(path)
		if len(name) > 40 {
			name = "..." + name[len(name)-37:]
		}
		stats.CurrentFile = name

		// Send match
		matchChan <- FileMatch{
			Path:    path,
			Size:    info.Size(),
			ModTime: modTime,
			Dev:     dev,
			Inode:   inode,
		}

		return nil
	})
}
