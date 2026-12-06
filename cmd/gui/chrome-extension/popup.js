const UDM_API = "http://127.0.0.1:8080";

document.addEventListener("DOMContentLoaded", async () => {
  const toggle = document.getElementById("enabledToggle");
  const askToggle = document.getElementById("askLocationToggle");
  const minSize = document.getElementById("minSizeSelect");
  const dot = document.getElementById("statusDot");
  const statusText = document.getElementById("statusText");
  const bypassBtn = document.getElementById("bypassSiteBtn");

  chrome.storage.local.get({ enabled: true, askLocation: true, minSizeMB: 0, bypassDomains: [] }, async (cfg) => {
    toggle.checked = cfg.enabled;
    askToggle.checked = cfg.askLocation !== false;
    minSize.value = String(cfg.minSizeMB);

    // Check active tab hostname for "Skip this site" toggle
    try {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (tab && tab.url && (tab.url.startsWith("http://") || tab.url.startsWith("https://"))) {
        const host = new URL(tab.url).hostname.toLowerCase();
        let list = cfg.bypassDomains || [];
        const renderBypass = () => {
          const isSkipped = list.includes(host);
          bypassBtn.style.display = "block";
          bypassBtn.textContent = isSkipped ? `✓ Re-enable for ${host}` : `Skip interception on ${host}`;
        };
        renderBypass();
        bypassBtn.addEventListener("click", () => {
          if (list.includes(host)) {
            list = list.filter((d) => d !== host);
          } else {
            list = [...list, host];
          }
          chrome.storage.local.set({ bypassDomains: list }, renderBypass);
        });
      }
    } catch (_) {}
  });

  toggle.addEventListener("change", () => {
    chrome.storage.local.set({ enabled: toggle.checked });
  });

  askToggle.addEventListener("change", () => {
    chrome.storage.local.set({ askLocation: askToggle.checked });
  });

  minSize.addEventListener("change", () => {
    chrome.storage.local.set({ minSizeMB: parseInt(minSize.value, 10) || 0 });
  });

  try {
    const resp = await fetch(`${UDM_API}/api/settings/get`);
    if (resp.ok) {
      dot.classList.add("on");
      statusText.textContent = "UDM Connected";
    } else {
      statusText.textContent = "UDM Offline";
    }
  } catch (e) {
    statusText.textContent = "UDM Offline";
  }
});
