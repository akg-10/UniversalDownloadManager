const UDM_API = "http://127.0.0.1:8080";

const DEFAULT_SETTINGS = {
  enabled: true,
  askLocation: true,
  minSizeMB: 0, // 0 = intercept all HTTP/HTTPS downloads
  bypassDomains: []
};

function updateBadge(enabled) {
  chrome.action.setBadgeText({ text: enabled ? "" : "OFF" });
  if (!enabled) {
    chrome.action.setBadgeBackgroundColor({ color: "#64748b" });
  }
}

chrome.runtime.onInstalled.addListener(() => {
  chrome.storage.local.get(DEFAULT_SETTINGS, (res) => {
    chrome.storage.local.set(res);
    updateBadge(res.enabled);
  });

  chrome.contextMenus.create({
    id: "udm-download-link",
    title: "Download with Universal Download Manager",
    contexts: ["link", "video", "audio", "image"]
  });
});

chrome.storage.onChanged.addListener((changes) => {
  if (changes.enabled) {
    updateBadge(changes.enabled.newValue);
  }
});

chrome.contextMenus.onClicked.addListener(async (info, tab) => {
  const url = info.linkUrl || info.srcUrl;
  if (url && (url.startsWith("http://") || url.startsWith("https://"))) {
    const cfg = await chrome.storage.local.get(DEFAULT_SETTINGS);
    const referer = (tab && tab.url) ? tab.url : "";
    const headers = await buildHeaders(url, referer);
    await sendToUDM(url, "", headers, cfg.askLocation !== false);
  }
});

chrome.downloads.onDeterminingFilename.addListener((item, suggest) => {
  const url = item.finalUrl || item.url || "";

  // Ignore non-HTTP(S) schemes (blob:, data:, chrome-extension:, etc.)
  if (!url.startsWith("http://") && !url.startsWith("https://")) {
    suggest();
    return false;
  }

  // Never intercept requests from UDM itself or exports created by other extensions
  if (url.startsWith(UDM_API) || item.byExtensionId) {
    suggest();
    return false;
  }

  (async () => {
    let handled = false;
    try {
      const cfg = await chrome.storage.local.get(DEFAULT_SETTINGS);
      if (!cfg.enabled) {
        return;
      }

      // Check per-domain bypass list
      try {
        const hostname = new URL(url).hostname.toLowerCase();
        if ((cfg.bypassDomains || []).some((d) => hostname === d || hostname.endsWith("." + d))) {
          return;
        }
      } catch (_) {}

      // Handle unknown size (-1) explicitly: only skip if size is known and below threshold
      const minBytes = (cfg.minSizeMB || 0) * 1024 * 1024;
      if (minBytes > 0 && item.fileSize > 0 && item.fileSize < minBytes) {
        return;
      }

      const headers = await buildHeaders(url, item.referrer || "");
      const ok = await sendToUDM(url, item.filename || "", headers, cfg.askLocation !== false);
      if (ok) {
        handled = true;
        chrome.downloads.cancel(item.id, () => {
          if (chrome.runtime.lastError) {
            // Ignore if already canceled
          }
          chrome.downloads.erase({ id: item.id });
        });
      }
    } catch (e) {
      // Fall back to Chrome on any unexpected error
    } finally {
      if (!handled) {
        suggest();
      }
    }
  })();

  return true; // Keep suggest callback valid for async handling
});

async function buildHeaders(targetUrl, referer) {
  const headers = {
    "User-Agent": navigator.userAgent
  };
  if (referer) {
    headers["Referer"] = referer;
  }
  try {
    const cookies = await chrome.cookies.getAll({ url: targetUrl });
    if (cookies && cookies.length > 0) {
      headers["Cookie"] = cookies.map((c) => `${c.name}=${c.value}`).join("; ");
    }
  } catch (_) {}
  return headers;
}

async function sendToUDM(url, filename, headers, prompt) {
  try {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 1500);

    const resp = await fetch(`${UDM_API}/api/queue/add`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url, filename, headers, prompt }),
      signal: controller.signal
    });
    clearTimeout(timer);
    return resp.ok;
  } catch (e) {
    return false;
  }
}
