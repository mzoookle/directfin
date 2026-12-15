(() => {
  "use strict";
  const form = document.getElementById("youtube-watch-later");
  const status = document.getElementById("youtube-watch-later-status");
  if (!form || !status || !window.fetch) return;
  const op = form.querySelector('input[name="op"]');
  const button = form.querySelector('button[type="submit"]');
  if (!op || !button) return;
  let pending = false;
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (pending) return;
    const desired = op.value;
    if (desired !== "add" && desired !== "remove") return;
    pending = true;
    button.disabled = true;
    status.textContent = "Updating Watch Later…";
    try {
      const response = await fetch("/browse/youtube/watch_later", {
        method: "POST", credentials: "same-origin", redirect: "error",
        headers: { Accept: "application/json" },
        body: new URLSearchParams(new FormData(form))
      });
      if (response.status !== 204) throw new Error("Watch Later unavailable");
      op.value = desired === "add" ? "remove" : "add";
      button.textContent = desired === "add" ? "Remove from Watch Later" : "Save to Watch Later";
      status.textContent = desired === "add" ? "Saved to Watch Later." : "Removed from Watch Later.";
    } catch (_) {
      status.textContent = "Watch Later could not be updated. Playback is unaffected. Try again.";
    } finally {
      pending = false;
      button.disabled = false;
    }
  });
})();
