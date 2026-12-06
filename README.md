# Universal Download Manager (UDM)

[![Built with Antigravity](https://img.shields.io/badge/Built%20with-Antigravity-4285F4?style=flat-square&logo=google)](https://github.com/google-deepmind)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Platform: Windows 64-bit](https://img.shields.io/badge/Platform-Windows%2064--bit-blue.svg)](#)
[![Go Version](https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=flat-square&logo=go)](https://go.dev/)

A high-performance personal Internet Download Manager (IDM) alternative native to Windows. Built in pure Go with native WebView2 Fluent Dark UI, multi-connection segment acceleration, intelligent queue scheduling, in-app Telegram MTProto login & streaming, automatic channel scraping, and file-type storage routing.

> *Developed and pair-programmed with **[Antigravity](https://antigravity.google)** — Google DeepMind's advanced agentic coding environment.*

---

## Key Features

1. **Native Windows Fluent GUI (Dark Theme)**
   - Powered by native Windows WebView2 (Microsoft Edge Chromium runtime) with a Windows 11 dark title bar (`DwmSetWindowAttribute`), single-instance focus guard, and native Explorer **Open File** / **Show in Folder** actions.
   - Modern Chrome-style Windows Explorer folder picker (`IFileOpenDialog` / `FOS_PICKFOLDERS`) for all browse buttons.
   - 100% self-contained: compiles to a single native Windows 64-bit executable (`UDM.exe`) with embedded multi-resolution icon and zero console pop-up windows.

2. **High-Speed Multi-Connection Download Engine**
   - Concurrent byte-range downloads across configurable segments (4, 8, 16, 32 connections).
   - Direct-offset random access disk writes via `os.File.WriteAt` with pre-allocated file sizing — zero temporary file re-stitching overhead.
   - Resumable checkpointing (`.dmstate`) with automatic forward-progress retry tracking.

3. **Zero-Config In-App Telegram Login & MTProto Streaming**
   - **In-App Login Modal**: Sign in via **QR Code** (default) or **Phone Number + OTP + 2FA** directly inside the GUI — no manual JSON editing required.
   - **Persistent Status Indicator**: Live sidebar status pill (`Connected`, `Connecting`, `Not signed in`, `FloodWait`, or `Session expired`) with 1-click reconnect and log out.
   - **Full-Speed Direct Streaming**: Connects straight to Telegram's Data Centers (DC 1–5) via a 32-channel MTProto pool with asynchronous chunk prefetching and 64-bit offset support for >2 GB files.

4. **Queue Management, Temp Chunks & File-Type Routing**
   - **Filter & Search**: Filter downloads by *All*, *Active*, *Completed*, or *Failed* with live counts, search bar, and *Clear Completed*.
   - **Temp Chunks Directory**: Configure where active partial chunks and `.dmstate` files are staged before moving to the final destination.
   - **Default Locations by File Type**: Automatically route completed downloads to dedicated folders for **Videos**, **Music**, **Documents**, **Archives**, **Programs**, and **Images** (or fall back to the default Downloads folder).
   - **AppData State**: Stores settings, queue, and Telegram session cleanly in `%LOCALAPPDATA%\UniversalDownloadManager\` (or `./tg-data` when `portable.flag` or an existing `tg-data` folder is present).

5. **Telegram Channel Media Scraper & Batch Enqueuer**
   - Inspects any public or private channel/group for videos, audio, documents, and archives.
   - Optional batch destination folder and 1-click **"⚡ Download Selected"** enqueueing.

6. **Chrome Download Interception & Browser Integration**
   - **Manifest V3 Chrome Extension (Embedded)**: Automatically intercepts Chrome downloads via `chrome.downloads.onDeterminingFilename`, forwards `Cookie`, `Referer`, and `User-Agent` headers for authenticated links, and pops up UDM's **Add New Download** dialog to pick Save Location & Connections. Falls back cleanly to Chrome when UDM is closed.
   - **Non-blocking Clipboard Banner**: Detects copied download URLs or Telegram links in the background and surfaces a subtle download banner.
   - **Browser Bookmarklet & Local REST API**: 1-click bookmarklet and local endpoint (`http://127.0.0.1:8080/api/queue/add`).

---

## Project Structure

```text
UniversalDownloadManager/
├── cmd/
│   ├── gui/          # Native Windows WebView2 GUI desktop application (UDM.exe)
│   │   ├── app.ico   # Multi-resolution Windows icon (256, 128, 64, 48, 32, 16)
│   │   ├── app.rc    # Windows PE resource script
│   │   ├── main.go   # Embedded HTTP bridge, GUI host, and queue driver
│   │   └── web/      # Embedded Fluent Dark WebView2 frontend
│   ├── dm/           # Standalone high-speed CLI download engine (dm.exe)
│   └── tgbridge/     # Standalone local MTProto-to-HTTP streaming server
├── pkg/
│   ├── downloader/   # Multi-part chunk engine, disk writes, progress reporting
│   ├── tgauth/       # Telegram auth state machine (QR, Phone/OTP, 2FA, DC pool)
│   ├── tgbridge/     # Telegram DC connection pool and HTTP range streaming
│   ├── queue/        # Download queue scheduler, file-type routing, persistence
│   ├── tgscraper/    # Channel media history crawler & document extractor
│   ├── clipboard/    # Win32 clipboard API listener
│   └── dialog/       # Chrome-style IFileOpenDialog picker & Windows shell helpers
├── CHANGELOG.md
├── LICENSE           # MIT License
└── README.md
```

---

## Prerequisites

- **OS:** Windows 10 or Windows 11 (64-bit).
- **Go:** [Go 1.22+](https://go.dev/dl/) (tested with Go 1.25.5).
- **WebView2:** Built into Windows 10/11 by default. If missing, install the [Evergreen WebView2 Runtime](https://developer.microsoft.com/en-us/microsoft-edge/webview2/).
- **MinGW / GCC (Optional):** Required only if rebuilding `rsrc.syso` from `app.rc`.

---

## Building from Source

```powershell
git clone https://github.com/akg-10/UniversalDownloadManager.git
cd UniversalDownloadManager
go mod tidy
```

### Desktop GUI (`UDM.exe`)
```powershell
# (Optional) Inject default Telegram app credentials at build time:
go build -ldflags="-H windowsgui -s -w -X main.defaultAPIIDStr=YOUR_ID -X main.defaultAPIHash=YOUR_HASH" -o UDM.exe ./cmd/gui

# Or standard build (users can enter API ID/Hash in-app on first Telegram login):
go build -ldflags="-H windowsgui -s -w" -o UDM.exe ./cmd/gui
```

### Standalone CLI Engine (`dm.exe`)
```powershell
go build -ldflags="-s -w" -o dm.exe ./cmd/dm
```

---

## Quick Usage

1. Run `UDM.exe` (no config files needed for HTTP/HTTPS downloads).
2. To enable Telegram downloads and channel scraping, click the **Telegram** status pill in the bottom-left sidebar and sign in via **QR Code** or **Phone Number** (if no build-time API credentials were embedded, the modal guides you through entering your `api_id` and `api_hash` once).
3. Open **Settings** to configure your **Temp Chunks Directory**, **Default Download Directory**, and **Default Locations by File Type** (Videos, Music, Documents, Archives, Programs, Images) using the modern Explorer folder picker.

### CLI Engine (`dm.exe`)
```powershell
.\dm.exe -c 16 "https://example.com/largefile.zip"
```

---

## Acknowledgements

Built and pair-programmed using **[Antigravity](https://antigravity.google)**, Google DeepMind's agentic AI coding assistant.

---

## License

This project is licensed under the [MIT License](LICENSE).
