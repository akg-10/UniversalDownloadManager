# Changelog

All notable changes to **Universal Download Manager (UDM)** will be documented in this file.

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
