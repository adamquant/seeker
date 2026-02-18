package main

import (
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/filemax/filemax/pkg/termui"
)

// MatrixUI implements the retro terminal progress display
// This wraps the shared termui.MatrixBox for consistency
type MatrixUI struct {
	box        *termui.MatrixBox
	isRunning  bool
	fileTypes  string
	mode       string // "scan" or "copy"
	totalFiles int
	stopChan   chan bool
}

// NewMatrixUI creates a new matrix-style UI
func NewMatrixUI() *MatrixUI {
	return &MatrixUI{
		stopChan: make(chan bool),
	}
}

// Start initializes the display
func (ui *MatrixUI) Start(operation, fileTypes string) {
	ui.isRunning = true
	ui.fileTypes = fileTypes
	ui.mode = "scan"

	ui.box = termui.NewMatrixBox("SEEKER v2.0")
	ui.box.Start(operation)
}

// StartCopy switches to copy mode
func (ui *MatrixUI) StartCopy(totalFiles int) {
	ui.mode = "copy"
	ui.totalFiles = totalFiles

	// Create new box for copy phase
	ui.box = termui.NewMatrixBox("SEEKER v2.0")
	ui.box.Start("COPYING FILES")
	ui.box.UpdateTotal(int64(totalFiles))
}

// ScanComplete shows scan completion
func (ui *MatrixUI) ScanComplete(found int) {
	ui.box.Stop(true, fmt.Sprintf("SCAN COMPLETE - %d FILES", found))
}

// UpdateProgress runs in a goroutine to update the display
func (ui *MatrixUI) UpdateProgress(stats *Stats, stop <-chan bool) {
	ticker := time.NewTicker(200 * time.Millisecond) // 5 FPS
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if !ui.isRunning {
				continue
			}
			ui.updateStats(stats)
		}
	}
}

func (ui *MatrixUI) updateStats(stats *Stats) {
	if ui.mode == "copy" {
		copied := atomic.LoadInt64(&stats.FilesCopied)
		ui.box.UpdateProcessed(copied)
		ui.box.UpdateBytes(atomic.LoadInt64(&stats.BytesCopied), 0)
	} else {
		scanned := atomic.LoadInt64(&stats.FilesScanned)
		ui.box.UpdateProcessed(scanned)

		// For scanning, we don't know total so estimate
		total := scanned + 1000
		if scanned > 10000 {
			total = scanned + 5000
		}
		ui.box.UpdateTotal(total)
		ui.box.UpdateBytes(atomic.LoadInt64(&stats.BytesFound), 0)
	}

	// Update current file
	currentFile := stats.CurrentFile
	if currentFile == "" {
		if ui.mode == "scan" {
			currentFile = "scanning..."
		} else {
			currentFile = "copying..."
		}
	}
	ui.box.UpdateCurrentItem(currentFile)
}

// Stop ends the display
func (ui *MatrixUI) Stop(completed bool, message string) {
	ui.isRunning = false
	ui.box.Stop(completed, message)
}

// setupInterruptHandler is kept for compatibility
func (ui *MatrixUI) setupInterruptHandler() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-c
		ui.isRunning = false
		ui.box.Stop(false, "ABORTED")
		fmt.Println("\n\n⚠️  Search aborted by user")
		os.Exit(1)
	}()
}
