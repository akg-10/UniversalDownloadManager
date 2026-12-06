# Changelog

All notable changes to **Universal Download Manager (UDM)** will be documented in this file.

## [1.2.0] - 2026-12-06

### Added
- **Hardened Chrome Extension & Prompt Flow**:
  - Forward `Cookie`, `Referer`, and `User-Agent` headers from Chrome to `pkg/downloader` for authenticated/login-gated downloads.
  - Added `Ask Where to Save (Dialog)` toggle, `Skip interception on <site>` per-domain bypass, `byExtensionId` guard, and `OFF` toolbar badge.
  - Added direct WebView2 dispatch (`wv.Dispatch`) and `SetWindowPos` foreground surfacing so intercepted Chrome downloads immediately pop up the **Add New Download** dialog.
  - Added Save Location & Connections prompt dialog for **Telegram Scraper** batch downloads.
- **AI-Agent Readiness & Indexing**:
  - Renamed Go module path to `github.com/akg-10/UniversalDownloadManager` for `pkg.go.dev` indexing and `go install`.
  - Added `--json` and `--version` flags to `cmd/dm` (`dm.exe`) returning structured JSON (`status`, `final_url`, `file_path`, `bytes`, `duration_ms`, `connections`, `sha256`, `error`).
  - Added `llms.txt`, `skills/universal-download-manager/SKILL.md`, and `openapi.yaml`.
- **Production Test Suite & GitHub Actions CI/CD**:
  - Added unit and HTTP API tests across `pkg/downloader`, `pkg/queue`, `pkg/tgauth`, and `cmd/gui` (`api_test.go`).
  - Added `.github/workflows/ci.yml` (`go vet`, `go test`, `go test -race`) and `.github/workflows/release.yml` (automated Windows binaries + `SHA256SUMS.txt` + release notes).

### Security & Fixes
- Restricted CORS on `/api/queue/add` and `/api/settings/get` to `chrome-extension://` and `127.0.0.1` origins, and enforced `Content-Type: application/json` on POST requests.
- Added `sanitizeFilename` in `pkg/queue` (traversal stripping, illegal Windows characters, and reserved device name guards like `CON`/`CON.txt`/`NUL`).
- Fixed `go vet` `unsafe.Pointer` warning in `pkg/clipboard/clipboard.go` using `lstrlenW` + `RtlMoveMemory`.
- Fixed data race in `pkg/queue/manager.go` (`GetItems()` deep-copy + `StatusDownloading` set under lock).

## [1.1.0] - 2026-12-06

### Added
- **Chrome Download Interception Extension (`cmd/gui/chrome-extension`)**:
  - Added an embedded Manifest V3 Chrome extension that intercepts HTTP/HTTPS downloads, forwards `Cookie`, `Referer`, and `User-Agent` headers, supports per-domain bypass and min-size filtering, and brings UDM to the foreground with the **Add New Download** dialog (Save Location & Connections).
  - Added 1-click **Open Chrome Extension Folder** extraction in Settings.
  - Added Save Location & Connections prompt dialog for **Telegram Scraper** batch downloads.
- **In-App Telegram Login & Auth State Machine (`pkg/tgauth`)**:
  - Added QR Code login (auto-refreshing scannable QR) and Phone + OTP + 2FA cloud password login directly inside the GUI.
  - Added 1-step in-app API ID/Hash setup modal and `-ldflags` build-time credential injection support (`defaultAPIIDStr`, `defaultAPIHash`), eliminating manual `config.json` editing.
  - Added persistent sidebar Telegram status pill (`Connected`, `Connecting`, `Not signed in`, `FloodWait`, `Error`), reconnect, and log out controls.
  - Added automatic session recovery / clear on `AUTH_KEY_UNREGISTERED` or `SESSION_REVOKED`, plus human-readable `FLOOD_WAIT` and auth error messages.
- **Chrome-Style Modern Folder Picker (`pkg/dialog`)**:
  - Replaced legacy `FolderBrowserDialog` PowerShell prompt with native Windows COM `IFileOpenDialog` (`FOS_PICKFOLDERS`).
- **Storage & File-Type Routing (`pkg/queue`)**:
  - Added **Default Locations by File Type** in Settings for Videos, Music, Documents, Archives, Programs, and Images.
  - Added dedicated **Temp Chunks Directory** configuration in Settings alongside Default Download Directory.
  - Added `%LOCALAPPDATA%\UniversalDownloadManager\` state storage for non-portable installs (preserving existing `tg-data/` or `portable.flag` setups).
- **Windows Shell & UI Polish**:
  - Added Windows 11 dark title bar (`DwmSetWindowAttribute`) and single-instance mutex guard (`AcquireSingleInstance`).
  - Added **Open File**, **Show in Folder** (`explorer.exe /select,`), **Retry**, and **Clear Completed** actions.
  - Added download filter tabs (*All*, *Active*, *Completed*, *Failed*) with live counts, search bar, non-blocking clipboard link banner, and contextual Telegram sign-in gate in Channel Scraper.

### Fixed
- Fixed Telegram failing to connect when `UDM.exe` was launched outside a directory containing `./tg-data` or when `session.json` was missing/expired.

## [1.0.0] - 2026-11-09

### Added
- Initial release of **Universal Download Manager (UDM)** with native WebView2 dark UI, multi-connection segmented HTTP downloader (`os.File.WriteAt`, `.dmstate` checkpointing), direct Telegram MTProto DC pooling, channel media scraper, queue scheduler, clipboard watcher, browser bookmarklet, and embedded multi-resolution Windows icon.
