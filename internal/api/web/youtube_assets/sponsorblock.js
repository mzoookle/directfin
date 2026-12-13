(() => {
  "use strict";
  const video = document.getElementById("youtube-video");
  const enabled = document.getElementById("youtube-sponsor-enabled");
  const settings = document.getElementById("youtube-sponsor-categories");
  const status = document.getElementById("youtube-sponsor-status");
  const canvas = document.getElementById("youtube-sponsor-markers");
  if (!video || !enabled || !settings || !status || !canvas) return;
  const categories = {
    sponsor: ["Sponsor", "#00d400"], selfpromo: ["Self-promotion", "#ffff00"],
    interaction: ["Interaction reminder", "#cc00ff"], intro: ["Intro / intermission", "#00ffff"],
    outro: ["Outro", "#0202ed"], preview: ["Preview / recap", "#008fd6"],
    music_offtopic: ["Non-music section", "#ff69b4"], filler: ["Filler", "#7300ff"],
    hook: ["Hook", "#d69e00"]
  };
  const key = "directfin.youtube.sponsorblock.v1";
  let prefs = { enabled: true, categories: ["sponsor", "selfpromo", "interaction", "music_offtopic"] };
  try {
    const saved = JSON.parse(localStorage.getItem(key));
    if (saved && typeof saved.enabled === "boolean" && Array.isArray(saved.categories)) {
      prefs = { enabled: saved.enabled, categories: saved.categories.filter(c => Object.hasOwn(categories, c)) };
    }
  } catch (_) { /* Private browsing or storage restrictions. */ }
  enabled.checked = prefs.enabled;
  let segments = [], loaded = false, loading = false;
  const skipped = new Set();
  const boxes = new Map();
  function save() {
    prefs = { enabled: enabled.checked, categories: [...boxes].filter(([, box]) => box.checked).map(([c]) => c) };
    try { localStorage.setItem(key, JSON.stringify(prefs)); } catch (_) { /* Optional persistence. */ }
    draw();
  }
  for (const [category, [label]] of Object.entries(categories)) {
    const row = document.createElement("label");
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = prefs.categories.includes(category);
    const swatch = document.createElement("span");
    swatch.className = "youtube-sponsor-swatch youtube-sponsor-" + category;
    swatch.setAttribute("aria-hidden", "true");
    row.append(box, swatch, document.createTextNode(label));
    settings.append(row);
    boxes.set(category, box);
    box.addEventListener("change", save);
  }
  function activeSegments() {
    const d = video.duration;
    if (!Number.isFinite(d) || d <= 0) return [];
    // SponsorBlock durations may be absent or zero for older submissions.
    // Reject known stale edits rather than seeking to mismatched timestamps.
    return segments.filter(s => s.start < d && s.end <= d + 2 && (!s.duration || Math.abs(s.duration - d) <= 2));
  }
  // Browsers do not expose a portable way to paint native seek tracks.
  // Install one accessible seek control, retaining native controls if setup fails.
  const controls = document.getElementById("youtube-sponsor-controls");
  const seek = document.getElementById("youtube-sponsor-seek");
  const play = document.getElementById("youtube-sponsor-play");
  const time = document.getElementById("youtube-sponsor-time");
  const mute = document.getElementById("youtube-sponsor-mute");
  const volume = document.getElementById("youtube-sponsor-volume");
  const native = document.getElementById("youtube-sponsor-native");
  const speed = document.getElementById("youtube-sponsor-speed");
  const pip = document.getElementById("youtube-sponsor-pip");
  const frame = document.getElementById("youtube-player-frame");
  let custom = false, scrubbing = false, drawingContext;
  function formatTime(value) {
    const n = Number.isFinite(value) && value > 0 ? Math.floor(value) : 0;
    const seconds = String(n % 60).padStart(2, "0");
    return n >= 3600 ? `${Math.floor(n / 3600)}:${String(Math.floor(n / 60) % 60).padStart(2, "0")}:${seconds}` : `${Math.floor(n / 60)}:${seconds}`;
  }
  function draw() {
    if (!custom) return;
    const d = video.duration, valid = Number.isFinite(d) && d > 0;
    const position = scrubbing ? Number(seek.value) : video.currentTime;
    const current = valid ? Math.max(0, Math.min(d, Number.isFinite(position) ? position : 0)) : 0;
    seek.disabled = !valid;
    if (valid) seek.max = String(d);
    if (!scrubbing) seek.value = String(current);
    time.textContent = `${formatTime(current)} / ${formatTime(d)}`;
    seek.setAttribute("aria-valuetext", `${formatTime(current)} of ${formatTime(d)}`);
    const width = Math.max(1, Math.round(canvas.clientWidth * (window.devicePixelRatio || 1)));
    if (canvas.width !== width) canvas.width = width;
    if (canvas.height !== 10) canvas.height = 10;
    const ctx = drawingContext;
    ctx.globalAlpha = 1;
    ctx.fillStyle = "#526070";
    ctx.fillRect(0, 0, width, 10);
    if (!valid) return;
    const x = t => Math.max(0, Math.min(width, t / d * width));
    ctx.fillStyle = "#a3acb6";
    for (let i = 0; i < video.buffered.length; i++) {
      const start = x(video.buffered.start(i)), end = x(video.buffered.end(i));
      ctx.fillRect(start, 0, Math.max(0, end - start), 10);
    }
    ctx.fillStyle = "#e1edf8";
    ctx.fillRect(0, 0, x(current), 10);
    // Paint SponsorBlock colors on the very same track, above played/buffered progress.
    if (prefs.enabled) for (const s of activeSegments()) {
      ctx.fillStyle = categories[s.category][1];
      ctx.globalAlpha = prefs.categories.includes(s.category) ? 1 : .35;
      const left = x(s.start), right = x(s.end);
      ctx.fillRect(left, 0, Math.max(1, right - left), 10);
    }
    ctx.globalAlpha = 1;
  }
  function syncButtons() {
    if (!custom) return;
    const playing = !video.paused && !video.ended;
    play.textContent = playing ? "Pause" : "Play";
    play.setAttribute("aria-label", play.textContent);
    const silent = video.muted || video.volume === 0;
    mute.textContent = silent ? "Unmute" : "Mute";
    mute.setAttribute("aria-label", mute.textContent);
    volume.value = String(video.muted ? 0 : video.volume);
    if (speed) speed.value = String(video.playbackRate);
  }
  function endScrub(commit) {
    if (!scrubbing) return;
    scrubbing = false;
    frame.classList.remove("youtube-seek-active");
    if (commit && Number.isFinite(video.duration) && video.duration > 0) {
      try { video.currentTime = Math.max(0, Math.min(video.duration, Number(seek.value))); } catch (_) { /* Source changed. */ }
    }
    draw();
  }
  function switchControls(useNative) {
    if (!controls || !drawingContext) return;
    endScrub(false);
    custom = !useNative;
    controls.hidden = useNative;
    video.controls = useNative;
    if (native) native.checked = useNative;
    syncButtons(); draw();
  }
  function setupControls() {
    if (!controls || !seek || !play || !time || !mute || !volume || !frame || !native) return;
    try {
      drawingContext = canvas.getContext("2d");
      if (!drawingContext || !video.buffered) return;
      // A browser offering only native video fullscreen needs its native UI.
      if (!document.fullscreenEnabled && typeof video.webkitEnterFullscreen === "function") {
        native.checked = true;
        native.disabled = true;
        return;
      }
      seek.addEventListener("input", () => { scrubbing = true; frame.classList.add("youtube-seek-active"); draw(); });
      seek.addEventListener("change", () => { if (!scrubbing) scrubbing = true; endScrub(true); });
      seek.addEventListener("pointercancel", () => endScrub(false));
      seek.addEventListener("blur", () => endScrub(false));
      play.addEventListener("click", () => { if (video.paused || video.ended) Promise.resolve(video.play()).catch(() => {}); else video.pause(); });
      mute.addEventListener("click", () => { if (video.volume === 0) { video.volume = 1; video.muted = false; } else video.muted = !video.muted; });
      volume.addEventListener("input", () => { video.volume = Number(volume.value); video.muted = false; });
      if (speed) speed.addEventListener("change", () => { video.playbackRate = Number(speed.value); });
      native.addEventListener("change", () => switchControls(native.checked));
      if (pip && document.pictureInPictureEnabled && video.requestPictureInPicture) {
        pip.hidden = false;
        pip.addEventListener("click", async () => { try { if (document.pictureInPictureElement === video) await document.exitPictureInPicture(); else await video.requestPictureInPicture(); } catch (_) { /* Not available for this source. */ } });
      }
      for (const event of ["play", "pause", "ended", "volumechange", "ratechange", "loadedmetadata", "emptied"]) video.addEventListener(event, syncButtons);
      for (const event of ["timeupdate", "progress", "seeking", "seeked"]) video.addEventListener(event, draw);
      video.addEventListener("emptied", () => endScrub(false));
      switchControls(false);
    } catch (_) {
      custom = false; controls.hidden = true; video.controls = true; native.checked = true; native.disabled = true;
    }
  }
  function skip() {
    if (!prefs.enabled || video.paused || video.ended || video.seeking || scrubbing) return;
    const now = video.currentTime;
    const rows = activeSegments().filter(s => prefs.categories.includes(s.category) && !skipped.has(s));
    let end = now;
    const hit = [];
    // Merge overlapping enabled segments, but never jump across a gap.
    for (const s of rows) {
      if (s.start <= end && s.end > now && (end > now || s.start <= now)) {
        hit.push(s);
        end = Math.max(end, s.end);
      }
    }
    if (!hit.length || end - now < .05) return;
    try {
      video.currentTime = Math.min(end, video.duration);
      for (const s of hit) skipped.add(s);
      status.textContent = "Skipped " + categories[hit[0].category][0] + ". Seek back to replay it.";
    } catch (_) { /* A source may be changing during fallback. */ }
  }
  async function load() {
    if (!prefs.enabled || loading || loaded) return;
    loading = true;
    status.textContent = "Loading segments…";
    try {
      const res = await fetch("/browse/youtube/sponsorblock?v=" + encodeURIComponent(video.dataset.videoId), { credentials: "same-origin", cache: "no-store" });
      if (!res.ok) throw new Error("Unavailable");
      const data = await res.json();
      if (!Array.isArray(data) || data.length > 512) throw new Error("Invalid segments");
      segments = data.filter(s => s && Object.hasOwn(categories, s.category) && Number.isFinite(s.start) && Number.isFinite(s.end) && s.start >= 0 && s.end > s.start && (!s.duration || Number.isFinite(s.duration))).sort((a,b) => a.start-b.start || a.end-b.end);
      loaded = true;
      status.textContent = segments.length ? `${segments.length} segment(s) available.` : "No segments found.";
      draw(); skip();
    } catch (_) { status.textContent = "SponsorBlock unavailable. Playback is unaffected."; }
    finally { loading = false; }
  }
  enabled.addEventListener("change", () => { save(); if (prefs.enabled) load(); });
  video.addEventListener("timeupdate", skip);
  video.addEventListener("playing", skip);
  video.addEventListener("ended", () => skipped.clear());
  for (const event of ["loadedmetadata", "durationchange", "emptied"]) video.addEventListener(event, draw);
  document.addEventListener("fullscreenchange", draw);
  window.addEventListener("resize", draw);
  if (typeof ResizeObserver !== "undefined") new ResizeObserver(draw).observe(canvas.parentElement);
  setupControls();
  if (prefs.enabled) load(); else status.textContent = "SponsorBlock disabled.";
})();
