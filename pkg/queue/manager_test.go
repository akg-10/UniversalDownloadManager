package queue

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSanitizeFilename(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"../../Startup/evil.exe", "evil.exe"},
		{`C:\Windows\System32\bad<file>:name?.zip`, "bad_file__name_.zip"},
		{"CON", "_CON"},
		{"CON.txt", "_CON.txt"},
		{"nul", "_nul"},
		{"report.pdf. . ", "report.pdf"},
		{"...", ""},
		{"", ""},
	}
	for _, tc := range cases {
		got := sanitizeFilename(tc.in)
		if got != tc.want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveCategoryDir(t *testing.T) {
	s := Settings{
		DownloadDir: `D:\Downloads`,
		CategoryDirs: map[string]string{
			"videos":    `E:\Videos`,
			"music":     `E:\Music`,
			"documents": `E:\Docs`,
			"archives":  `E:\Archives`,
			"programs":  `E:\Apps`,
			"images":    `E:\Pictures`,
		},
	}

	tests := map[string]string{
		"movie.mkv":       `E:\Videos`,
		"song.FLAC":       `E:\Music`,
		"paper.pdf":       `E:\Docs`,
		"backup.7z":       `E:\Archives`,
		"installer.msi":   `E:\Apps`,
		"photo.webp":      `E:\Pictures`,
		"unknown.custom":  `D:\Downloads`,
	}

	for name, want := range tests {
		if got := resolveCategoryDir(name, s); got != want {
			t.Errorf("resolveCategoryDir(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestQueuePersistenceRecovery(t *testing.T) {
	dataDir := t.TempDir()
	items := []*DownloadItem{
		{
			ID:       "job-1",
			URL:      "https://example.com/file.bin",
			Filename: "file.bin",
			Status:   StatusDownloading,
		},
	}
	raw, _ := json.Marshal(items)
	if err := os.WriteFile(filepath.Join(dataDir, "queue.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(dataDir, 0, nil)
	defer mgr.Stop()

	got := mgr.GetItems()
	if len(got) != 1 || got[0].Status != StatusPaused {
		t.Fatalf("expected recovered Downloading item to reset to Paused, got %+v", got)
	}
}

func TestMaxConcurrentCap(t *testing.T) {
	var currentActive int32
	var maxObserved int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			w.Header().Set("Content-Length", "1024")
			w.WriteHeader(http.StatusOK)
			return
		}
		cur := atomic.AddInt32(&currentActive, 1)
		for {
			prev := atomic.LoadInt32(&maxObserved)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxObserved, prev, cur) {
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(strings.Repeat("a", 1024)))
		atomic.AddInt32(&currentActive, -1)
	}))
	defer server.Close()

	dataDir := t.TempDir()
	mgr := NewManager(dataDir, 0, nil)
	defer mgr.Stop()

	s := mgr.GetSettings()
	s.DownloadDir = filepath.Join(dataDir, "dl")
	s.TempDir = filepath.Join(dataDir, "tmp")
	s.MaxConcurrent = 2
	s.DefaultParts = 1
	if err := mgr.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 5; i++ {
		if _, err := mgr.AddItem(server.URL, "", "", 1); err != nil {
			t.Fatal(err)
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		allDone := true
		for _, it := range mgr.GetItems() {
			if it.Status != StatusCompleted {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if observed := atomic.LoadInt32(&maxObserved); observed > 2 {
		t.Fatalf("max concurrent downloads exceeded limit 2: observed %d", observed)
	}
}
