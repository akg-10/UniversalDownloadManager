package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/akg-10/UniversalDownloadManager/pkg/clipboard"
	"github.com/akg-10/UniversalDownloadManager/pkg/dialog"
	"github.com/akg-10/UniversalDownloadManager/pkg/queue"
	"github.com/akg-10/UniversalDownloadManager/pkg/tgauth"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

//go:embed all:web
var webFS embed.FS

//go:embed all:chrome-extension
var chromeExtFS embed.FS

// Optional build-time Telegram app credentials injected via -ldflags.
var (
	defaultAPIIDStr string
	defaultAPIHash  string
)

const appWindowTitle = "Universal Download Manager"

func resolveDataDir(flagVal string) string {
	if flagVal != "" {
		return flagVal
	}
	exePath, err := os.Executable()
	if err == nil {
		exeDir := filepath.Dir(exePath)
		if _, err := os.Stat(filepath.Join(exeDir, "portable.flag")); err == nil {
			return filepath.Join(exeDir, "tg-data")
		}
		// Preserve existing local tg-data folder if already present next to executable
		if info, err := os.Stat(filepath.Join(exeDir, "tg-data")); err == nil && info.IsDir() {
			return filepath.Join(exeDir, "tg-data")
		}
	}
	// Preserve ./tg-data if launched from a dev directory that already has it
	if info, err := os.Stat("tg-data"); err == nil && info.IsDir() {
		return "tg-data"
	}

	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		return filepath.Join(localAppData, "UniversalDownloadManager")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(cfgDir, "UniversalDownloadManager")
	}
	return "tg-data"
}

func main() {
	mutexHandle, ok := dialog.AcquireSingleInstance(appWindowTitle)
	if !ok {
		return
	}
	if mutexHandle != 0 {
		defer windows.CloseHandle(mutexHandle)
	}

	portFlag := flag.Int("port", 8080, "Port for internal service")
	dataDirFlag := flag.String("data-dir", "", "Data directory")
	flag.Parse()

	dataDir := resolveDataDir(*dataDirFlag)
	_ = os.MkdirAll(dataDir, 0700)

	defaultAPIID, _ := strconv.Atoi(defaultAPIIDStr)
	runMain(*portFlag, dataDir, defaultAPIID, defaultAPIHash)
}

type InterceptedDownload struct {
	URL      string            `json:"url"`
	Filename string            `json:"filename,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
}

func newAppMux(
	dataDir string,
	queueMgr *queue.Manager,
	tgMgr *tgauth.Manager,
	onClipPop func() string,
	onPromptNotify func(),
	interceptMu *sync.Mutex,
	pendingIntercepts *[]InterceptedDownload,
) *http.ServeMux {
	mux := http.NewServeMux()

	// 1. Embedded UI
	distFS, err := fs.Sub(webFS, "web")
	if err == nil {
		mux.Handle("/", http.FileServer(http.FS(distFS)))
	}

	// 2. Queue API
	mux.HandleFunc("/api/queue/list", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(queueMgr.GetItems())
	})

	mux.HandleFunc("/api/queue/add", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "chrome-extension://") || strings.HasPrefix(origin, "http://127.0.0.1") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		var req struct {
			URL      string            `json:"url"`
			Filename string            `json:"filename"`
			SaveDir  string            `json:"save_dir"`
			Parts    int               `json:"parts"`
			Headers  map[string]string `json:"headers"`
			Prompt   *bool             `json:"prompt"`
		}

		var shouldPrompt bool
		if r.Method == http.MethodPost {
			if ct := r.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "application/json") {
				http.Error(w, `{"error": "Content-Type must be application/json"}`, http.StatusUnsupportedMediaType)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Prompt != nil {
				shouldPrompt = *req.Prompt
			} else if strings.HasPrefix(origin, "chrome-extension://") {
				shouldPrompt = true
			}
		} else {
			req.URL = r.URL.Query().Get("url")
			req.Filename = r.URL.Query().Get("filename")
			req.SaveDir = r.URL.Query().Get("save_dir")
			shouldPrompt = r.URL.Query().Get("prompt") == "true"
		}

		if req.URL == "" {
			http.Error(w, `{"error": "url required"}`, http.StatusBadRequest)
			return
		}

		if shouldPrompt {
			cleanName := ""
			if strings.TrimSpace(req.Filename) != "" {
				cleanName = filepath.Base(req.Filename)
			}
			interceptMu.Lock()
			*pendingIntercepts = append(*pendingIntercepts, InterceptedDownload{
				URL:      req.URL,
				Filename: cleanName,
				Headers:  req.Headers,
			})
			interceptMu.Unlock()
			if onPromptNotify != nil {
				go onPromptNotify()
			}
			_ = json.NewEncoder(w).Encode(map[string]bool{"prompted": true})
			return
		}

		item, err := queueMgr.AddItemWithHeaders(req.URL, req.Filename, req.SaveDir, req.Parts, req.Headers)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error": %q}`, err.Error()), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(item)
	})

	mux.HandleFunc("/api/queue/pause", func(w http.ResponseWriter, r *http.Request) {
		_ = queueMgr.PauseItem(r.URL.Query().Get("id"))
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/resume", func(w http.ResponseWriter, r *http.Request) {
		_ = queueMgr.ResumeItem(r.URL.Query().Get("id"))
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/delete", func(w http.ResponseWriter, r *http.Request) {
		_ = queueMgr.DeleteItem(r.URL.Query().Get("id"), false)
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/pause-all", func(w http.ResponseWriter, r *http.Request) {
		queueMgr.PauseAll()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/resume-all", func(w http.ResponseWriter, r *http.Request) {
		queueMgr.ResumeAll()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/clear-completed", func(w http.ResponseWriter, r *http.Request) {
		queueMgr.ClearCompleted()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/open-file", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		item, ok := queueMgr.GetItem(id)
		if !ok || item.Destination == "" {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}
		if err := dialog.OpenFile(item.Destination); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/open-folder", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		item, ok := queueMgr.GetItem(id)
		if !ok {
			http.Error(w, "item not found", http.StatusNotFound)
			return
		}
		target := item.Destination
		if target == "" {
			target = item.CustomDir
		}
		if target == "" {
			target = queueMgr.GetSettings().DownloadDir
		}
		if err := dialog.OpenFolderAndSelect(target); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// 3. Modern Chrome-style Folder Picker API
	mux.HandleFunc("/api/dialog/select-folder", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		folder, err := dialog.SelectFolder()
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"path": folder})
	})

	// 4. Settings API
	mux.HandleFunc("/api/settings/get", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "chrome-extension://") || strings.HasPrefix(origin, "http://127.0.0.1") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		_ = json.NewEncoder(w).Encode(queueMgr.GetSettings())
	})

	mux.HandleFunc("/api/browser/open-extension", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		extDir := filepath.Join(dataDir, "chrome-extension")
		_ = os.MkdirAll(extDir, 0755)
		_ = fs.WalkDir(chromeExtFS, "chrome-extension", func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			rel, _ := filepath.Rel("chrome-extension", p)
			dst := filepath.Join(extDir, rel)
			if data, err := chromeExtFS.ReadFile(p); err == nil {
				_ = os.WriteFile(dst, data, 0644)
			}
			return nil
		})
		_ = dialog.OpenFolderAndSelect(filepath.Join(extDir, "manifest.json"))
		_ = json.NewEncoder(w).Encode(map[string]string{"path": extDir})
	})

	mux.HandleFunc("/api/settings/save", func(w http.ResponseWriter, r *http.Request) {
		var s queue.Settings
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := queueMgr.UpdateSettings(s); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// 5. Telegram Status & In-App Auth API
	mux.HandleFunc("/api/telegram/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	mux.HandleFunc("/api/telegram/credentials", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req struct {
			APIID   int    `json:"api_id"`
			APIHash string `json:"api_hash"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := tgMgr.SetCredentials(req.APIID, req.APIHash); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	mux.HandleFunc("/api/telegram/auth/qr", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := tgMgr.StartQRLogin(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	mux.HandleFunc("/api/telegram/auth/send-code", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req struct {
			Phone string `json:"phone"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := tgMgr.SendCode(req.Phone); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	mux.HandleFunc("/api/telegram/auth/verify-code", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := tgMgr.VerifyCode(req.Code); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	mux.HandleFunc("/api/telegram/auth/verify-2fa", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req struct {
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := tgMgr.Verify2FA(req.Password); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	mux.HandleFunc("/api/telegram/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := tgMgr.Logout(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	mux.HandleFunc("/api/telegram/reconnect", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		tgMgr.Reconnect()
		_ = json.NewEncoder(w).Encode(tgMgr.GetStatus())
	})

	// 6. Scraper API
	mux.HandleFunc("/api/scraper/scan", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		chURL := r.URL.Query().Get("url")
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = 100
		}

		items, err := tgMgr.ScrapeChannel(r.Context(), chURL, limit)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(items)
	})

	// 7. Clipboard & Intercept Pop APIs
	mux.HandleFunc("/api/intercept/pop", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		interceptMu.Lock()
		defer interceptMu.Unlock()
		if len(*pendingIntercepts) > 0 {
			next := (*pendingIntercepts)[0]
			*pendingIntercepts = (*pendingIntercepts)[1:]
			_ = json.NewEncoder(w).Encode(next)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{})
	})

	mux.HandleFunc("/api/clipboard/pop", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if onClipPop != nil {
			if link := onClipPop(); link != "" {
				_ = json.NewEncoder(w).Encode(map[string]string{"url": link})
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]string{})
	})

	// 8. Telegram Streaming API
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		targetLink := r.URL.Query().Get("link")
		if targetLink == "" {
			http.Error(w, "missing link parameter", http.StatusBadRequest)
			return
		}
		tgMgr.StreamFile(r.Context(), targetLink, w, r)
	})

	return mux
}

func runMain(portFlag int, dataDir string, defaultAPIID int, defaultAPIHash string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigChan
		cancel()
	}()

	var clipMu sync.Mutex
	var pendingClipboardLink string
	onClipLink := func(link string) {
		clipMu.Lock()
		pendingClipboardLink = link
		clipMu.Unlock()
	}
	popClip := func() string {
		clipMu.Lock()
		defer clipMu.Unlock()
		link := pendingClipboardLink
		pendingClipboardLink = ""
		return link
	}

	var interceptMu sync.Mutex
	var pendingIntercepts []InterceptedDownload
	var wvMu sync.RWMutex
	var wvInstance webview2.WebView

	queueMgr := queue.NewManager(dataDir, portFlag, nil)
	defer queueMgr.Stop()

	go clipboard.Watch(ctx, onClipLink)

	tgMgr := tgauth.NewManager(ctx, dataDir, defaultAPIID, defaultAPIHash)
	tgMgr.Start()

	mux := newAppMux(
		dataDir,
		queueMgr,
		tgMgr,
		popClip,
		func() {
			dialog.BringToFront(appWindowTitle)
			wvMu.RLock()
			wv := wvInstance
			wvMu.RUnlock()
			if wv != nil {
				wv.Dispatch(func() {
					wv.Eval("window.checkIntercepts && window.checkIntercepts();")
				})
			}
		},
		&interceptMu,
		&pendingIntercepts,
	)

	server := &http.Server{
		Addr:    fmt.Sprintf("127.0.0.1:%d", portFlag),
		Handler: mux,
	}

	go func() {
		_ = server.ListenAndServe()
	}()

	time.Sleep(250 * time.Millisecond)

	appURL := fmt.Sprintf("http://127.0.0.1:%d", portFlag)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  appWindowTitle,
			Width:  1180,
			Height: 780,
			IconId: 2,
			Center: true,
		},
	})

	if w == nil {
		fmt.Printf("[-] Failed to create native window. Open %s in your browser.\n", appURL)
		<-ctx.Done()
		return
	}

	defer w.Destroy()
	wvMu.Lock()
	wvInstance = w
	wvMu.Unlock()
	dialog.EnableDarkTitleBar(uintptr(w.Window()))
	w.SetSize(1180, 780, webview2.HintNone)
	w.Navigate(appURL)
	w.Run()
}
