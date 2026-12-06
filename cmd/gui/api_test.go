package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/akg-10/UniversalDownloadManager/pkg/queue"
	"github.com/akg-10/UniversalDownloadManager/pkg/tgauth"
)

func newTestMux(t *testing.T) (*http.ServeMux, *queue.Manager) {
	t.Helper()
	dataDir := t.TempDir()
	qMgr := queue.NewManager(dataDir, 0, nil)
	t.Cleanup(qMgr.Stop)
	tgMgr := tgauth.NewManager(context.Background(), dataDir, 0, "")
	var interceptMu sync.Mutex
	var pending []InterceptedDownload
	mux := newAppMux(dataDir, qMgr, tgMgr, nil, nil, &interceptMu, &pending)
	return mux, qMgr
}

func TestQueueAddCSRFAndCORS(t *testing.T) {
	mux, qMgr := newTestMux(t)

	// 1. Reject simple text/plain CSRF request
	req := httptest.NewRequest(http.MethodPost, "/api/queue/add", bytes.NewBufferString(`{"url":"https://example.com/a.zip"}`))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Origin", "https://evil.com")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain CSRF, got %d", rr.Code)
	}
	if rr.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("expected no CORS header for evil.com, got %q", rr.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. Allow chrome-extension:// origin and default prompt=true when omitted
	req2 := httptest.NewRequest(http.MethodPost, "/api/queue/add", bytes.NewBufferString(`{"url":"https://example.com/file.zip","filename":"file.zip"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rr2.Code)
	}
	if rr2.Header().Get("Access-Control-Allow-Origin") != "chrome-extension://abcdefghijklmnop" {
		t.Fatalf("expected CORS origin echo for chrome-extension, got %q", rr2.Header().Get("Access-Control-Allow-Origin"))
	}
	var resp map[string]bool
	_ = json.Unmarshal(rr2.Body.Bytes(), &resp)
	if !resp["prompted"] {
		t.Fatalf("expected prompted=true for chrome-extension origin, got %v", resp)
	}
	if len(qMgr.GetItems()) != 0 {
		t.Fatalf("expected item to wait for prompt instead of auto-queueing")
	}
}

func TestConcurrentInterceptPop(t *testing.T) {
	mux, _ := newTestMux(t)

	// Enqueue one intercepted download
	req := httptest.NewRequest(http.MethodPost, "/api/queue/add", bytes.NewBufferString(`{"url":"https://example.com/one.iso","prompt":true}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}

	const workers = 8
	var wg sync.WaitGroup
	var poppedCount int
	var mu sync.Mutex

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			popReq := httptest.NewRequest(http.MethodGet, "/api/intercept/pop", nil)
			popRR := httptest.NewRecorder()
			mux.ServeHTTP(popRR, popReq)
			var out InterceptedDownload
			_ = json.Unmarshal(popRR.Body.Bytes(), &out)
			if out.URL != "" {
				mu.Lock()
				poppedCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if poppedCount != 1 {
		t.Fatalf("expected exactly 1 worker to pop the intercepted download, got %d", poppedCount)
	}
}
