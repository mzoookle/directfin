(() => {
  "use strict";
  const node = document.getElementById("youtube-history");
  const video = document.querySelector(".player-area video");
  if (!node || !video || !node.dataset.csrf) return;
  const status = document.getElementById("youtube-history-status");
  const report = text => { if (status) status.textContent = text; };
  const maxMS = 604800000;
  const period = 15000;
  const timeout = () => typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function" ? {signal: AbortSignal.timeout(7000)} : {};
  const request = (op, fields = {}, options = {}) => fetch("/browse/youtube/history", {
    method: "POST", credentials: "same-origin", redirect: "error", cache: "no-store",
    body: new URLSearchParams({csrf: node.dataset.csrf, op, v: node.dataset.video, ...fields}), ...options
  });
  let canSync = node.dataset.progressReady === "true";
  const initial = Number(node.dataset.positionMs || 0);
  let resumePending = canSync && Number.isSafeInteger(initial) && initial >= 5000 && initial <= maxMS;
  let resumeAttempted = false;
  let saved = false, starting = false, lease = "", sequence = 0, stopped = false;
  let pending = null, sending = false, nextAttempt = 0, lastSampleAt = 0, lastSample = null;
  let finished = false, played = false;
  let leaving = false;
  function attemptResume() {
    if (!resumePending || video.readyState < 1 || !Number.isFinite(video.duration) || video.duration <= 0) return;
    const target = initial / 1000;
    if (target >= video.duration) { resumePending = false; return; }
    try {
      if (!resumeAttempted || (!video.seeking && Math.abs(video.currentTime - target) > 1)) {
        resumeAttempted = true;
        video.currentTime = target;
      }
      if (!video.seeking && Math.abs(video.currentTime - target) <= 1) {
        resumePending = false;
        report("Resuming saved playback position.");
      }
    } catch (_) { /* Try again when the stream becomes seekable. */ }
  }
  // Run after any MP4 fallback loadedmetadata listener has restored its position.
  function onMetadata() { queueMicrotask(attemptResume); }
  for (const event of ["loadedmetadata", "canplay", "seeked"]) video.addEventListener(event, onMetadata);
  onMetadata();
  function sample() {
    const durationMs = Number.isFinite(video.duration) && video.duration > 0 ? Math.round(video.duration * 1000) : 0;
    let positionMs = finished ? 0 : Math.round(video.currentTime * 1000);
    if (!Number.isSafeInteger(positionMs) || positionMs < 0 || positionMs > maxMS || durationMs > maxMS) return null;
    if (durationMs > 0) positionMs = Math.min(positionMs, durationMs);
    return {positionMs, durationMs};
  }
  function same(a, b) { return a && b && a.positionMs === b.positionMs && a.durationMs === b.durationMs; }
  function watchedEnough() {
    let watched = 0;
    for (let i = 0; i < video.played.length; i++) watched += video.played.end(i) - video.played.start(i);
    return watched >= 5 || (video.ended && watched > 0);
  }
  async function record() {
    if (saved || starting || stopped || leaving || Date.now() < nextAttempt || !watchedEnough()) return;
    // A failed resume read or unsuccessful initial seek must never overwrite the server's position.
    if (resumePending) { canSync = false; resumePending = false; }
    starting = true;
    try {
      if (canSync && sample()) {
        const response = await request("progress-start", {}, timeout());
        if (response.status !== 200) throw new Error("start failed");
        const progress = await response.json();
        if (!/^[0-9a-f]{32}$/.test(progress.lease || "")) throw new Error("invalid lease");
        lease = progress.lease;
      } else {
        const response = await request("add", {}, timeout());
        if (response.status !== 204) throw new Error("history unavailable");
      }
      saved = true;
      report(lease ? "YouTube playback progress synchronized." : "Saved to YouTube history.");
      if (lease) checkpoint(true);
    } catch (_) {
      // An ambiguous start may have succeeded. Never mint a second lease from this page.
      if (canSync) stopped = true;
      else nextAttempt = Date.now() + period;
      report("History or progress could not be saved. Playback is unaffected.");
    } finally { starting = false; }
  }
  async function drain() {
    if (!lease || stopped || leaving || sending || !pending || Date.now() < nextAttempt) return;
    const value = pending;
    pending = null;
    sending = true;
    try {
      const response = await request("progress-put", {...value, lease, sequence: ++sequence}, timeout());
      if ([400, 401, 403, 404, 409].includes(response.status)) {
        stopped = true;
        pending = null;
        report(response.status === 409 ? "Progress is controlled by another playback session or history was removed." : "Progress synchronization unavailable.");
      } else if (response.status !== 204) throw new Error("checkpoint unavailable");
    } catch (_) {
      if (!pending) pending = value;
      nextAttempt = Date.now() + period;
      report("Progress could not be saved. Playback is unaffected.");
    } finally {
      sending = false;
      if (!stopped && pending && !leaving && Date.now() >= nextAttempt) void drain();
    }
  }
  function checkpoint(force = false) {
    if (!lease || stopped || leaving || !played || resumePending || video.readyState < 1 || video.seeking) return;
    const now = Date.now();
    if (!force && now - lastSampleAt < period) return;
    const value = sample();
    if (!value) return;
    lastSampleAt = now;
    if (!same(value, lastSample)) { lastSample = value; pending = value; }
    void drain();
  }
  video.addEventListener("playing", () => { played = true; finished = false; attemptResume(); });
  video.addEventListener("timeupdate", () => { void record(); checkpoint(); });
  video.addEventListener("seeked", () => { if (!video.ended) finished = false; checkpoint(true); });
  video.addEventListener("pause", () => { checkpoint(true); });
  video.addEventListener("ended", () => { finished = true; void record(); checkpoint(true); });
  document.addEventListener("visibilitychange", () => { if (document.hidden) checkpoint(true); });
  window.addEventListener("pagehide", () => {
    // keepalive is best effort. A higher sequence supersedes an in-flight PUT.
    leaving = true;
    if (!lease || stopped || !played || resumePending) return;
    const value = video.readyState >= 1 && !video.seeking ? sample() : lastSample;
    if (value) void request("progress-put", {...value, lease, sequence: ++sequence}, {keepalive: true}).catch(() => {});
  });
  window.addEventListener("pageshow", event => { if (event.persisted) { leaving = false; checkpoint(true); } });
})();
