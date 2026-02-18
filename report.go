package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ReportData holds information for the summary report
type ReportData struct {
	Timestamp     time.Time
	FileTypes     string
	StartDate     string
	EndDate       string
	SearchPaths   []string
	TotalFound    int
	TotalCopied   int
	TotalBytes    int64
	Errors        []string
	TopSourceDirs map[string]int
}

// generateReport creates a summary report in the destination directory
func generateReport(dest string, matches []FileMatch, config Config, stats *Stats, errors []string) error {
	reportPath := filepath.Join(dest, "seeker-report.txt")

	file, err := os.Create(reportPath)
	if err != nil {
		return err
	}
	defer file.Close()

	writer := bufio.NewWriter(file)

	// Header
	writer.WriteString("═══════════════════════════════════════════════════════════════════\n")
	writer.WriteString("                    S E E K E R   R E P O R T                      \n")
	writer.WriteString("═══════════════════════════════════════════════════════════════════\n\n")

	// Timestamp
	writer.WriteString(fmt.Sprintf("Generated: %s\n\n", time.Now().Format("2006-01-02 15:04:05")))

	// Search Configuration
	writer.WriteString("SEARCH CONFIGURATION\n")
	writer.WriteString("───────────────────────────────────────────────────────────────────\n")
	writer.WriteString(fmt.Sprintf("File Types:      %s\n", buildFileTypeSummary(config)))

	if config.From != "" {
		writer.WriteString(fmt.Sprintf("Start Date:      %s\n", config.From))
	}
	if config.To != "" {
		writer.WriteString(fmt.Sprintf("End Date:        %s\n", config.To))
	}

	// Search paths
	paths := getSearchPaths(config)
	if len(paths) > 0 {
		writer.WriteString(fmt.Sprintf("Search Paths:    %d volume(s)\n", len(paths)))
		for _, path := range paths {
			writer.WriteString(fmt.Sprintf("                 - %s\n", path))
		}
	}

	writer.WriteString(fmt.Sprintf("Destination:     %s\n", dest))
	writer.WriteString("\n")

	// Results Summary
	writer.WriteString("RESULTS SUMMARY\n")
	writer.WriteString("───────────────────────────────────────────────────────────────────\n")
	writer.WriteString(fmt.Sprintf("Total Files Found:    %d\n", len(matches)))
	writer.WriteString(fmt.Sprintf("Total Files Copied:   %d\n", stats.FilesCopied))
	writer.WriteString(fmt.Sprintf("Success Rate:         %.1f%%\n", float64(stats.FilesCopied)*100.0/float64(len(matches))))

	// Calculate total size
	var totalSize int64
	for _, match := range matches {
		totalSize += match.Size
	}
	writer.WriteString(fmt.Sprintf("Total Size:           %s\n", formatBytes(totalSize)))
	writer.WriteString("\n")

	// File breakdown by extension
	writer.WriteString("FILE BREAKDOWN BY TYPE\n")
	writer.WriteString("───────────────────────────────────────────────────────────────────\n")
	extCount := make(map[string]int)
	extSize := make(map[string]int64)
	for _, match := range matches {
		ext := strings.ToLower(filepath.Ext(match.Path))
		extCount[ext]++
		extSize[ext] += match.Size
	}

	// Sort extensions by count
	var exts []string
	for ext := range extCount {
		exts = append(exts, ext)
	}
	sort.Slice(exts, func(i, j int) bool {
		return extCount[exts[i]] > extCount[exts[j]]
	})

	for _, ext := range exts {
		writer.WriteString(fmt.Sprintf("%-10s %5d files (%s)\n",
			ext, extCount[ext], formatBytes(extSize[ext])))
	}
	writer.WriteString("\n")

	// Top source directories
	writer.WriteString("TOP SOURCE DIRECTORIES\n")
	writer.WriteString("───────────────────────────────────────────────────────────────────\n")
	dirCount := make(map[string]int)
	for _, match := range matches {
		dir := filepath.Dir(match.Path)
		dirCount[dir]++
	}

	// Sort directories by count
	var dirs []string
	for dir := range dirCount {
		dirs = append(dirs, dir)
	}
	sort.Slice(dirs, func(i, j int) bool {
		return dirCount[dirs[i]] > dirCount[dirs[j]]
	})

	// Show top 10 directories
	for i, dir := range dirs {
		if i >= 10 {
			break
		}
		writer.WriteString(fmt.Sprintf("%-50s %5d files\n",
			truncateString(dir, 50), dirCount[dir]))
	}
	if len(dirs) > 10 {
		writer.WriteString(fmt.Sprintf("... and %d more directories\n", len(dirs)-10))
	}
	writer.WriteString("\n")

	// Errors (if any)
	if len(errors) > 0 {
		writer.WriteString("ERRORS ENCOUNTERED\n")
		writer.WriteString("───────────────────────────────────────────────────────────────────\n")
		writer.WriteString(fmt.Sprintf("Total Errors: %d\n\n", len(errors)))
		for i, err := range errors {
			if i >= 20 {
				writer.WriteString(fmt.Sprintf("... and %d more errors\n", len(errors)-20))
				break
			}
			writer.WriteString(fmt.Sprintf("- %s\n", err))
		}
		writer.WriteString("\n")
	}

	// File list (first 100 files)
	writer.WriteString("FILES COPIED (first 100)\n")
	writer.WriteString("───────────────────────────────────────────────────────────────────\n")
	for i, match := range matches {
		if i >= 100 {
			writer.WriteString(fmt.Sprintf("\n... and %d more files\n", len(matches)-100))
			break
		}
		writer.WriteString(fmt.Sprintf("%-60s %s %s\n",
			truncateString(filepath.Base(match.Path), 60),
			formatBytes(match.Size),
			match.ModTime.Format("2006-01-02")))
	}

	writer.WriteString("\n═══════════════════════════════════════════════════════════════════\n")
	writer.WriteString("Report generated by Seeker v2.0\n")
	writer.WriteString("═══════════════════════════════════════════════════════════════════\n")

	return writer.Flush()
}

// truncateString truncates a string to max length with ellipsis
func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

// formatBytes formats byte size to human readable string
func formatBytes(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	if size < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	if size < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	}
	if size < 1024*1024*1024*1024 {
		return fmt.Sprintf("%.1f GB", float64(size)/(1024*1024*1024))
	}
	return fmt.Sprintf("%.1f TB", float64(size)/(1024*1024*1024*1024))
}
