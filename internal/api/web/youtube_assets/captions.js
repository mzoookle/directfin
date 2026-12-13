(() => {
  "use strict";
  const video = document.getElementById("youtube-video");
  const select = document.getElementById("youtube-captions");
  const status = document.getElementById("youtube-captions-status");
  if (!video || !select || !status || !video.dataset.videoId) return;
  const endpoint = "/browse/youtube/captions";
  const params = new URLSearchParams({v: video.dataset.videoId});
  let rows = [], current = null;
  function removeTrack() {
    if (current) {
      current.track.mode = "disabled";
      current.remove();
      current = null;
    }
  }
  function enable() {
    removeTrack();
    const row = rows[Number(select.value)];
    if (select.value === "" || !row) { status.textContent = "Captions off."; return; }
    const track = document.createElement("track");
    track.kind = "subtitles";
    track.label = row.label;
    track.srclang = row.languageCode;
    const query = new URLSearchParams(params);
    query.set("label", row.label);
    track.src = endpoint + "?" + query;
    current = track;
    status.textContent = "Loading captions…";
    track.addEventListener("load", () => {
      if (current !== track) return;
      track.track.mode = "showing";
      status.textContent = "Captions on.";
    });
    track.addEventListener("error", () => {
      if (current !== track) return;
      removeTrack();
      select.value = "";
      status.textContent = "Captions unavailable. Select a track to retry.";
    });
    video.appendChild(track);
    track.track.mode = "showing";
  }
  select.addEventListener("change", enable);
  // dash.js and MP4 fallback may replace the media source. Keep the selected
  // native track attached and restore its mode after metadata loads.
  video.addEventListener("loadedmetadata", () => {
    if (current && select.value !== "") current.track.mode = "showing";
  });
  fetch(endpoint + "?" + params, {credentials: "same-origin", cache: "no-store"})
    .then(response => { if (!response.ok) throw new Error("captions"); return response.json(); })
    .then(data => {
      if (!Array.isArray(data)) throw new Error("captions");
      rows = data.filter(row => row && typeof row.label === "string" && typeof row.languageCode === "string").slice(0, 64);
      rows.forEach((row, i) => select.add(new Option(row.label, String(i))));
      select.disabled = rows.length === 0;
      status.textContent = rows.length ? "Captions off." : "No captions available.";
    })
    .catch(() => { status.textContent = "Caption list unavailable."; });
})();
