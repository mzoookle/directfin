(() => {
  "use strict";
  const video = document.getElementById("youtube-video");
  if (!video) return;
  const status = document.getElementById("youtube-player-status");
  const quality = document.getElementById("youtube-quality");
  const codec = document.getElementById("youtube-codec");
  const fallback = document.getElementById("youtube-fallback");
  const frame = document.getElementById("youtube-player-frame");
  const settings = document.getElementById("youtube-settings");
  const settingsStatus = document.getElementById("youtube-settings-status");
  const fullscreen = document.getElementById("youtube-fullscreen");
  if (settings) {
    document.addEventListener("pointerdown", e => {
      if (settings.open && !settings.contains(e.target)) settings.open = false;
    });
    document.addEventListener("keydown", e => {
      if (e.key === "Escape" && settings.open && !e.defaultPrevented) {
        settings.open = false;
        settings.querySelector("summary").focus();
        e.preventDefault();
      }
    });
  }
  // Fullscreen the entire frame, not only the video, to keep the settings
  // menu available. Leave native fullscreen alone on unsupported browsers.
  if (frame && fullscreen && document.fullscreenEnabled && frame.requestFullscreen && document.exitFullscreen) {
    fullscreen.hidden = false;
    if (video.controlsList) video.controlsList.add("nofullscreen");
    document.addEventListener("fullscreenchange", () => {
      const label = document.fullscreenElement === frame ? "Exit fullscreen" : "Enter fullscreen";
      fullscreen.setAttribute("aria-label", label);
      fullscreen.title = label;
    });
    fullscreen.addEventListener("click", async () => {
      if (settings) settings.open = false;
      try {
        if (document.fullscreenElement === frame) await document.exitFullscreen();
        else await frame.requestFullscreen();
      } catch (_) {
        // If fullscreen is blocked, restore the browser's original control.
        if (video.controlsList) video.controlsList.remove("nofullscreen");
        fullscreen.hidden = true;
        if (status) status.textContent = "Player fullscreen is unavailable. Use the native video controls if supported.";
      }
    });
  }
  // Native media controls do not expose their visibility to page scripts.
  // Match their fullscreen inactivity behavior without touching playback.
  if (frame && settings) {
    const tools = frame.querySelector(".youtube-player-tools");
    const idleDelay = 3000;
    let idleTimer;
    function scheduleHide() {
      clearTimeout(idleTimer);
      frame.classList.remove("youtube-tools-idle");
      if (document.fullscreenElement !== frame || video.paused || video.ended ||
          video.seeking || settings.open) return;
      idleTimer = setTimeout(() => {
        if (document.fullscreenElement === frame && !video.paused && !video.ended &&
            !video.seeking && !settings.open && !frame.classList.contains("youtube-seek-active") &&
            !tools?.querySelector(":focus-visible") && !frame.querySelector(".youtube-sponsor-controls :focus-visible")) {
          frame.classList.add("youtube-tools-idle");
        }
      }, idleDelay);
    }
    // Capture activity over the video, including its browser-native controls.
    for (const event of ["pointermove", "pointerdown", "touchstart", "focusin", "focusout"]) {
      frame.addEventListener(event, scheduleHide, { capture: true, passive: true });
    }
    document.addEventListener("keydown", () => {
      if (document.fullscreenElement === frame) scheduleHide();
    }, true);
    document.addEventListener("fullscreenchange", scheduleHide);
    settings.addEventListener("toggle", scheduleHide);
    for (const event of ["play", "playing", "pause", "ended", "seeking", "seeked", "emptied", "error"]) {
      video.addEventListener(event, scheduleHide);
    }
    window.addEventListener("pagehide", () => clearTimeout(idleTimer));
    window.addEventListener("pageshow", scheduleHide);
  }
  // Progressive-only pages share the frame controls but not dash.js.
  if (!video.dataset.manifest || !quality || !codec || !status) return;
  let player = null;
  let tracks = [];
  let stopped = false;
  const report = message => {
    status.textContent = message;
    if (settingsStatus) settingsStatus.textContent = message;
  };
  function stop() {
    stopped = true;
    if (player) { player.reset(); player = null; }
    quality.disabled = true;
    codec.disabled = true;
  }
  function useMP4() {
    if (!video.dataset.fallback) { report("No compatible MP4 fallback is available."); return; }
    const time = video.currentTime || 0;
    stop();
    video.addEventListener("loadedmetadata", () => {
      if (Number.isFinite(video.duration) && time < video.duration) video.currentTime = time;
    }, { once: true });
    video.src = video.dataset.fallback;
    video.load();
    if (fallback) fallback.disabled = true;
    report("Using progressive MP4. Press Play to start.");
  }
  if (fallback) fallback.addEventListener("click", useMP4);
  if (!window.dashjs || !window.MediaSource) {
    if (video.dataset.fallback) useMP4();
    else report("Adaptive playback is not supported by this browser.");
    return;
  }
  function refreshQuality() {
    if (!player || stopped) return;
    const old = quality.value;
    const reps = player.getRepresentationsByType("video") || [];
    quality.replaceChildren(new Option("Auto", "auto"));
    for (const rep of reps) {
      const label = `${rep.height || "?"}p · ${Math.round((rep.bandwidth || 0) / 1000)} kbps`;
      quality.add(new Option(label, String(rep.id)));
    }
    if ([...quality.options].some(o => o.value === old)) quality.value = old;
    quality.disabled = reps.length === 0;
  }
  function refreshTracks() {
    if (!player || stopped) return;
    tracks = player.getTracksFor("video") || [];
    codec.replaceChildren();
    const current = player.getCurrentTrackFor("video");
    for (const [i, track] of tracks.entries()) {
      const option = new Option(track.codec || track.codecs || `Format ${i + 1}`, String(i));
      codec.add(option);
      if (current && track.id === current.id) codec.value = String(i);
    }
    codec.disabled = tracks.length < 2;
  }
  try {
    player = dashjs.MediaPlayer().create();
    const events = dashjs.MediaPlayer.events;
    player.on(events.STREAM_INITIALIZED, () => {
      refreshTracks(); refreshQuality(); report("Adaptive playback ready. Press Play to start.");
    });
    if (events.TRACK_CHANGE_RENDERED) player.on(events.TRACK_CHANGE_RENDERED, () => { refreshTracks(); refreshQuality(); });
    player.on(events.QUALITY_CHANGE_RENDERED, e => {
      if (!stopped && e.mediaType === "video") { refreshQuality(); report("Adaptive playback active."); }
    });
    player.on(events.ERROR, () => {
      if (!stopped) report("Adaptive playback encountered an error. Reload or use MP4 if available.");
    });
    quality.addEventListener("change", () => {
      if (!player || stopped) return;
      const auto = quality.value === "auto";
      player.updateSettings({ streaming: { abr: { autoSwitchBitrate: { video: auto } } } });
      if (!auto) player.setRepresentationForTypeById("video", quality.value);
    });
    codec.addEventListener("change", () => {
      if (!player || stopped || !tracks[Number(codec.value)]) return;
      quality.value = "auto";
      player.updateSettings({ streaming: { abr: { autoSwitchBitrate: { video: true } } } });
      player.setCurrentTrack(tracks[Number(codec.value)]);
      refreshQuality();
    });
    player.initialize(video, video.dataset.manifest, false);
    window.addEventListener("pagehide", e => { if (!e.persisted) stop(); });
  } catch (_) {
    if (video.dataset.fallback) useMP4();
    else { stop(); report("Adaptive player could not initialize."); }
  }
})();
