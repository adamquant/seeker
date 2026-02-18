package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// FileCategories maps category names to their extensions
var FileCategories = map[string][]string{
	"image": {
		".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".tiff", ".tif",
		".heic", ".heif", ".raw", ".cr2", ".cr3", ".nef", ".arw", ".dng",
		".orf", ".rw2", ".pef", ".sr2", ".x3f", ".erf", ".mos", ".iiq",
		".svg", ".ico", ".psd", ".ai", ".eps", ".avif", ".jxl",
	},
	"video": {
		".mp4", ".mov", ".avi", ".mkv", ".m4v", ".mpg", ".mpeg", ".wmv",
		".flv", ".f4v", ".webm", ".3gp", ".3g2", ".ogv", ".m2v", ".m2ts",
		".mts", ".ts", ".vob", ".dv", ".qt", ".asf", ".rm", ".rmvb",
		".divx", ".xvid", ".mxf", ".gxf", ".swf", ".yuv",
	},
	"doc": {
		".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".txt",
		".rtf", ".odt", ".ods", ".odp", ".pages", ".numbers", ".key",
		".epub", ".mobi", ".azw", ".azw3", ".tex", ".md", ".markdown",
		".csv", ".tsv", ".xml", ".json", ".yaml", ".yml", ".html", ".htm",
	},
	"script": {
		".py", ".pyw", ".pyc", ".pyo", ".js", ".jsx", ".ts", ".tsx",
		".java", ".class", ".jar", ".cpp", ".cc", ".cxx", ".c", ".h",
		".hpp", ".hxx", ".go", ".rs", ".rb", ".erb", ".php", ".swift",
		".kt", ".kts", ".scala", ".sc", ".r", ".rmd", ".sh", ".bash",
		".zsh", ".fish", ".pl", ".pm", ".lua", ".vim", ".el", ".clj",
		".cljs", ".coffee", ".dart", ".groovy", ".gvy", ".gy", ".gsh",
		".ps1", ".psm1", ".bat", ".cmd", ".vb", ".vbs", ".fs", ".fsx",
		".ml", ".mli", ".hs", ".lhs", ".elm", ".erl", ".ex", ".exs",
		".nim", ".nims", ".cr", ".d", ".ada", ".adb", ".ads", ".m",
		".mm", ".pas", ".pp", ".lpr", ".dpr", ".dfm", ".f", ".for",
		".f90", ".f95", ".f03", ".cs", ".csx", ".vb", ".vbx",
	},
}

// Config holds all CLI arguments
type Config struct {
	Image             bool
	Video             bool
	Doc               bool
	Script            bool
	CustomTypes       string
	From              string
	To                string
	Dest              string
	SearchDir         string
	Volumes           string
	MinSize           string
	MaxSize           string
	PreserveStructure bool
	DryRun            bool
	Workers           int
}

// FileMatch represents a found file
type FileMatch struct {
	Path    string
	Size    int64
	ModTime time.Time
	Dev     uint64 // Device ID
	Inode   uint64 // Inode number
}

// FileID uniquely identifies a file by device and inode
type FileID struct {
	Dev   uint64
	Inode uint64
}

// Stats tracks scanning progress
type Stats struct {
	FilesScanned int64
	FilesFound   int64
	FilesCopied  int64
	BytesScanned int64
	BytesFound   int64
	BytesCopied  int64
	CurrentFile  string
	IsScanning   bool
	IsCopying    bool
}

func main() {
	config := parseFlags()

	if err := validateDestination(config.Dest); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	extensions := buildExtensionList(config)
	if len(extensions) == 0 {
		fmt.Fprintf(os.Stderr, "Error: No file types specified. Use --image, --video, --doc, --script, or --type\n")
		os.Exit(1)
	}

	paths := getSearchPaths(config)
	if len(paths) == 0 {
		fmt.Fprintf(os.Stderr, "Error: No valid search paths found\n")
		os.Exit(1)
	}

	startDate, endDate, err := parseDateRange(config.From, config.To)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing dates: %v\n", err)
		os.Exit(1)
	}

	minSize, maxSize, err := parseSizeLimits(config.MinSize, config.MaxSize)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing sizes: %v\n", err)
		os.Exit(1)
	}

	stats := &Stats{}
	ui := NewMatrixUI()
	fileTypes := buildFileTypeSummary(config)

	stats.IsScanning = true
	ui.Start("SCANNING", fileTypes)

	matchChan := make(chan FileMatch, 1000)
	var wg sync.WaitGroup

	stopProgress := make(chan bool)
	go ui.UpdateProgress(stats, stopProgress)

	for _, path := range paths {
		wg.Add(1)
		go scanPath(path, extensions, startDate, endDate, minSize, maxSize, matchChan, stats, &wg)
	}

	go func() {
		wg.Wait()
		close(matchChan)
	}()

	var matches []FileMatch
	seenFiles := make(map[FileID]bool)
	var seenMutex sync.Mutex

	for match := range matchChan {
		// Skip if we've already seen this file (by device+inode)
		if match.Dev != 0 || match.Inode != 0 {
			fileID := FileID{Dev: match.Dev, Inode: match.Inode}
			seenMutex.Lock()
			if seenFiles[fileID] {
				seenMutex.Unlock()
				atomic.AddInt64(&stats.FilesFound, -1) // Decrement since we're skipping
				atomic.AddInt64(&stats.BytesFound, -match.Size)
				continue
			}
			seenFiles[fileID] = true
			seenMutex.Unlock()
		}
		matches = append(matches, match)
	}

	stats.IsScanning = false
	ui.ScanComplete(len(matches))
	time.Sleep(500 * time.Millisecond)

	if len(matches) == 0 {
		ui.Stop(true, "NO FILES FOUND")
		os.Exit(0)
	}

	if config.DryRun {
		ui.Stop(true, fmt.Sprintf("DRY RUN - %d FILES FOUND", len(matches)))
		os.Exit(0)
	}

	stats.IsCopying = true
	ui.StartCopy(len(matches))

	copyFiles(matches, config.Dest, config.PreserveStructure, stats, config.Workers)

	stats.IsCopying = false
	close(stopProgress)

	ui.Stop(true, fmt.Sprintf("COPIED %d/%d FILES", stats.FilesCopied, len(matches)))

	fmt.Printf("\nGenerating report...\n")
	var errors []string
	if err := generateReport(config.Dest, matches, config, stats, errors); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Could not generate report: %v\n", err)
	} else {
		fmt.Printf("Report saved to: %s\n", filepath.Join(config.Dest, "seeker-report.txt"))
	}
}

func parseFlags() Config {
	var config Config

	flag.BoolVar(&config.Image, "image", false, "Search for image files")
	flag.BoolVar(&config.Video, "video", false, "Search for video files")
	flag.BoolVar(&config.Doc, "doc", false, "Search for documents")
	flag.BoolVar(&config.Script, "script", false, "Search for scripts and code files")
	flag.StringVar(&config.CustomTypes, "type", "", "Additional file extensions (comma-separated)")
	flag.StringVar(&config.CustomTypes, "t", "", "Additional file extensions (shorthand)")
	flag.StringVar(&config.From, "from", "", "Start date (YYYY-MM-DD)")
	flag.StringVar(&config.To, "to", "", "End date (YYYY-MM-DD)")
	flag.StringVar(&config.Dest, "dest", "", "Destination directory (required)")
	flag.StringVar(&config.Dest, "d", "", "Destination directory (shorthand)")
	flag.StringVar(&config.SearchDir, "search-dir", "", "Specific directory to search")
	flag.StringVar(&config.Volumes, "volumes", "", "Specific volumes to search (comma-separated)")
	flag.StringVar(&config.MinSize, "min-size", "", "Minimum file size (e.g., 1KB, 1MB, 1GB)")
	flag.StringVar(&config.MaxSize, "max-size", "", "Maximum file size (e.g., 1KB, 1MB, 1GB)")
	flag.BoolVar(&config.PreserveStructure, "preserve-structure", false, "Preserve directory structure")
	flag.BoolVar(&config.DryRun, "dry-run", false, "Show what would be copied without copying")
	flag.IntVar(&config.Workers, "workers", 8, "Number of parallel workers")

	flag.Parse()

	if config.Dest == "" {
		fmt.Fprintf(os.Stderr, "Error: --dest is required\n\n")
		flag.Usage()
		os.Exit(1)
	}

	return config
}

func validateDestination(dest string) error {
	if strings.HasPrefix(dest, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("could not get home directory: %w", err)
		}
		dest = filepath.Join(home, dest[1:])
	}

	info, err := os.Stat(dest)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("destination exists but is not a directory: %s", dest)
		}
		testFile := filepath.Join(dest, ".write_test_"+fmt.Sprintf("%d", time.Now().UnixNano()))
		f, err := os.Create(testFile)
		if err != nil {
			return fmt.Errorf("destination directory is not writable: %s", dest)
		}
		f.Close()
		os.Remove(testFile)
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(dest, 0755); err != nil {
			return fmt.Errorf("cannot create destination directory: %w", err)
		}
		testFile := filepath.Join(dest, ".write_test_"+fmt.Sprintf("%d", time.Now().UnixNano()))
		f, err := os.Create(testFile)
		if err != nil {
			return fmt.Errorf("created destination but cannot write to it: %w", err)
		}
		f.Close()
		os.Remove(testFile)
	} else {
		return fmt.Errorf("cannot access destination: %w", err)
	}

	return nil
}

func buildExtensionList(config Config) map[string]bool {
	extensions := make(map[string]bool)

	if config.Image {
		for _, ext := range FileCategories["image"] {
			extensions[ext] = true
		}
	}
	if config.Video {
		for _, ext := range FileCategories["video"] {
			extensions[ext] = true
		}
	}
	if config.Doc {
		for _, ext := range FileCategories["doc"] {
			extensions[ext] = true
		}
	}
	if config.Script {
		for _, ext := range FileCategories["script"] {
			extensions[ext] = true
		}
	}

	if config.CustomTypes != "" {
		for _, ext := range strings.Split(config.CustomTypes, ",") {
			ext := strings.TrimSpace(strings.ToLower(ext))
			if ext != "" {
				if !strings.HasPrefix(ext, ".") {
					ext = "." + ext
				}
				extensions[ext] = true
			}
		}
	}

	return extensions
}

func getSearchPaths(config Config) []string {
	var paths []string

	if config.SearchDir != "" {
		path := config.SearchDir
		if strings.HasPrefix(path, "~") {
			home, _ := os.UserHomeDir()
			path = filepath.Join(home, path[1:])
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			paths = append(paths, path)
		}
	} else if config.Volumes != "" {
		for _, vol := range strings.Split(config.Volumes, ",") {
			vol = strings.TrimSpace(vol)
			if strings.HasPrefix(vol, "~") {
				home, _ := os.UserHomeDir()
				vol = filepath.Join(home, vol[1:])
			}
			if info, err := os.Stat(vol); err == nil && info.IsDir() {
				paths = append(paths, vol)
			}
		}
	} else {
		paths = getSystemVolumes()
	}

	return paths
}

func getSystemVolumes() []string {
	var volumes []string
	seen := make(map[string]bool)

	volumes = append(volumes, "/")
	seen["/"] = true

	if entries, err := os.ReadDir("/Volumes"); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				volPath := filepath.Join("/Volumes", entry.Name())
				// skip symlinks back to root (boot volume)
				if !seen[volPath] && !isSameAsRoot(volPath) {
						volumes = append(volumes, volPath)
						seen[volPath] = true
					}
				}
			}
		}
	}

	return volumes
}

// isSameAsRoot reports whether volPath is on the same filesystem as /
func isSameAsRoot(volPath string) bool {
	rootInfo, err1 := os.Stat("/")
	volInfo, err2 := os.Stat(volPath)
	if err1 != nil || err2 != nil {
		return false
	}
	return os.SameFile(rootInfo, volInfo)
}

func parseDateRange(from, to string) (startDate, endDate time.Time, err error) {
	if from != "" {
		startDate, err = parseDate(from)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid start date: %w", err)
		}
	}

	if to != "" {
		endDate, err = parseDate(to)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid end date: %w", err)
		}
		// Set to end of day
		endDate = endDate.Add(24*time.Hour - time.Second)
	}

	return startDate, endDate, nil
}

func parseDate(dateStr string) (time.Time, error) {
	formats := []string{
		"2006-01-02",
		"2006-01-02 15:04",
		"2006-01-02 15:04:05",
		"02/01/2006",
		"01/02/2006",
		"02-01-2006",
		"01-02-2006",
	}

	for _, format := range formats {
		if t, err := time.Parse(format, dateStr); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("could not parse date: %s", dateStr)
}

func parseSizeLimits(minStr, maxStr string) (minSize, maxSize int64, err error) {
	if minStr != "" {
		minSize, err = parseSize(minStr)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid min size: %w", err)
		}
	}

	if maxStr != "" {
		maxSize, err = parseSize(maxStr)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid max size: %w", err)
		}
	}

	return minSize, maxSize, nil
}

func parseSize(sizeStr string) (int64, error) {
	sizeStr = strings.ToUpper(strings.TrimSpace(sizeStr))

	suffixes := []struct {
		suffix     string
		multiplier int64
	}{
		{"TB", 1024 * 1024 * 1024 * 1024},
		{"GB", 1024 * 1024 * 1024},
		{"MB", 1024 * 1024},
		{"KB", 1024},
		{"B", 1},
	}

	for _, s := range suffixes {
		if strings.HasSuffix(sizeStr, s.suffix) {
			valueStr := strings.TrimSuffix(sizeStr, s.suffix)
			var value float64
			if _, err := fmt.Sscanf(valueStr, "%f", &value); err != nil {
				return 0, fmt.Errorf("invalid size value: %s", sizeStr)
			}
			return int64(value * float64(s.multiplier)), nil
		}
	}

	// No suffix - assume bytes
	var value int64
	if _, err := fmt.Sscanf(sizeStr, "%d", &value); err != nil {
		return 0, fmt.Errorf("invalid size value: %s", sizeStr)
	}
	return value, nil
}

func buildFileTypeSummary(config Config) string {
	var types []string
	if config.Image {
		types = append(types, "IMAGES")
	}
	if config.Video {
		types = append(types, "VIDEOS")
	}
	if config.Doc {
		types = append(types, "DOCUMENTS")
	}
	if config.Script {
		types = append(types, "SCRIPTS")
	}
	if config.CustomTypes != "" {
		types = append(types, fmt.Sprintf("CUSTOM(%s)", config.CustomTypes))
	}
	return strings.Join(types, ", ")
}
