package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := []struct {
		input      string
		wantErr    bool
		wantYear   int
		wantMonth  time.Month
		wantDay    int
	}{
		{"2024-01-15", false, 2024, time.January, 15},
		{"2024-12-31", false, 2024, time.December, 31},
		{"15/01/2024", false, 2024, time.January, 15},
		{"2024-01-15 10:30", false, 2024, time.January, 15},
		{"invalid", true, 0, 0, 0},
		{"", true, 0, 0, 0},
	}
	for _, c := range cases {
		got, err := parseDate(c.input)
		if c.wantErr {
			if err == nil {
				t.Errorf("parseDate(%q): expected error, got nil", c.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseDate(%q): unexpected error: %v", c.input, err)
			continue
		}
		if got.Year() != c.wantYear || got.Month() != c.wantMonth || got.Day() != c.wantDay {
			t.Errorf("parseDate(%q) = %v, want %d-%02d-%02d",
				c.input, got, c.wantYear, c.wantMonth, c.wantDay)
		}
	}
}

func TestParseDateRange(t *testing.T) {
	start, end, err := parseDateRange("2024-01-01", "2024-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if start.Year() != 2024 || start.Month() != time.January || start.Day() != 1 {
		t.Errorf("unexpected start: %v", start)
	}
	if end.Year() != 2024 || end.Month() != time.December || end.Day() != 31 {
		t.Errorf("unexpected end: %v", end)
	}

	start2, end2, err2 := parseDateRange("", "")
	if err2 != nil {
		t.Fatal(err2)
	}
	if !start2.IsZero() || !end2.IsZero() {
		t.Error("empty range should produce zero times")
	}

	_, _, err3 := parseDateRange("not-a-date", "")
	if err3 == nil {
		t.Error("expected error for invalid start date")
	}

	_, _, err4 := parseDateRange("", "not-a-date")
	if err4 == nil {
		t.Error("expected error for invalid end date")
	}
}

func TestParseSize(t *testing.T) {
	cases := []struct {
		input    string
		expected int64
		wantErr  bool
	}{
		{"1KB", 1024, false},
		{"1MB", 1024 * 1024, false},
		{"1GB", 1024 * 1024 * 1024, false},
		{"1TB", 1024 * 1024 * 1024 * 1024, false},
		{"512", 512, false},
		{"1.5KB", 1536, false},
		{"invalid", 0, true},
	}
	for _, c := range cases {
		got, err := parseSize(c.input)
		if c.wantErr {
			if err == nil {
				t.Errorf("parseSize(%q): expected error, got nil", c.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseSize(%q): unexpected error: %v", c.input, err)
			continue
		}
		if got != c.expected {
			t.Errorf("parseSize(%q) = %d, want %d", c.input, got, c.expected)
		}
	}
}

func TestParseSizeLimits(t *testing.T) {
	min, max, err := parseSizeLimits("1MB", "1GB")
	if err != nil {
		t.Fatal(err)
	}
	if min != 1024*1024 {
		t.Errorf("min = %d, want %d", min, 1024*1024)
	}
	if max != 1024*1024*1024 {
		t.Errorf("max = %d, want %d", max, 1024*1024*1024)
	}

	min2, max2, err2 := parseSizeLimits("", "")
	if err2 != nil {
		t.Fatal(err2)
	}
	if min2 != 0 || max2 != 0 {
		t.Error("empty limits should be zero")
	}

	_, _, err3 := parseSizeLimits("bad", "")
	if err3 == nil {
		t.Error("expected error for invalid min size")
	}
}

func TestBuildExtensionList(t *testing.T) {
	exts := buildExtensionList(Config{Image: true})
	if !exts[".jpg"] {
		t.Error("expected .jpg in image extensions")
	}
	if !exts[".png"] {
		t.Error("expected .png in image extensions")
	}
	if exts[".mp4"] {
		t.Error("did not expect .mp4 without video flag")
	}

	exts2 := buildExtensionList(Config{Video: true})
	if !exts2[".mp4"] {
		t.Error("expected .mp4 in video extensions")
	}

	exts3 := buildExtensionList(Config{CustomTypes: "xyz,abc"})
	if !exts3[".xyz"] || !exts3[".abc"] {
		t.Error("expected custom extensions with dot prefix")
	}

	exts4 := buildExtensionList(Config{CustomTypes: ".psd"})
	if !exts4[".psd"] {
		t.Error("expected .psd custom extension")
	}
}

func TestBuildFileTypeSummary(t *testing.T) {
	got := buildFileTypeSummary(Config{Image: true, Video: true})
	if got != "IMAGES, VIDEOS" {
		t.Errorf("got %q, want %q", got, "IMAGES, VIDEOS")
	}

	if buildFileTypeSummary(Config{}) != "" {
		t.Error("expected empty summary for empty config")
	}

	if buildFileTypeSummary(Config{Script: true}) != "SCRIPTS" {
		t.Errorf("unexpected summary for script-only config")
	}
}

func TestGetUniquePath(t *testing.T) {
	dir := t.TempDir()

	nonExistent := filepath.Join(dir, "new.txt")
	if got := getUniquePath(nonExistent); got != nonExistent {
		t.Errorf("getUniquePath(%q) = %q, want same path", nonExistent, got)
	}

	existing := filepath.Join(dir, "exists.txt")
	if err := os.WriteFile(existing, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	got := getUniquePath(existing)
	want := filepath.Join(dir, "exists_1.txt")
	if got != want {
		t.Errorf("getUniquePath(%q) = %q, want %q", existing, got, want)
	}
}
