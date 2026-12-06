---
name: universal-download-manager
description: Accelerate large HTTP/HTTPS downloads, resumable multi-GB transfers, and Telegram channel media downloads on Windows using Universal Download Manager (`dm.exe --json` CLI or `UDM.exe` local REST API) instead of single-stream `curl` or `Invoke-WebRequest`.
---

# Universal Download Manager (UDM) Skill

Use Universal Download Manager whenever a task involves downloading large files (>50 MB), unstable connections needing `.dmstate` resume checkpoints, multi-connection acceleration (4–32 parallel byte-range segments), or Telegram (`t.me/...`) media links.

## 1. Check Availability

```powershell
dm.exe --version
```

If `dm.exe` is not on `PATH`, install it with Go:
```powershell
go install github.com/akg-10/UniversalDownloadManager/cmd/dm@latest
```

## 2. Fast Headless CLI Download (`--json`)

Always pass `--json` when calling `dm.exe` from an agent so `stdout` returns a single clean JSON object with `file_path`, `bytes`, `duration_ms`, `connections`, and `sha256`:

```powershell
dm.exe -c 16 -d "D:\Downloads" --json "https://example.com/archive.zip"
```

- Exit `0`: Download succeeded; parse `file_path` and `sha256` from stdout.
- Exit `1`: Network/probe/I/O error; inspect `error` in stdout JSON. Re-running the exact same command resumes from `.dmstate`.
- Exit `2`: Invalid CLI flags or missing URL.

## 3. Enqueue into Running `UDM.exe` GUI (Optional)

If `UDM.exe` is running on `http://127.0.0.1:8080`, you can queue background downloads (or Telegram `t.me/...` links) via its REST API:

```powershell
Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:8080/api/queue/add" `
  -ContentType "application/json" `
  -Body '{"url":"https://example.com/file.iso","parts":16,"prompt":false}'
```
