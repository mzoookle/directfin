(() => {
  "use strict";
  const node = document.getElementById("youtube-history");
  const video = document.querySelector(".player-area video");
  if (!node || !video || !node.dataset.csrf) return;
  const status = document.getElementById("youtube-history-status");
  let saved = false, pending = false, nextAttempt = 0;
  async function record() {
    if (saved || pending || Date.now() < nextAttempt) return;
    let watched = 0;
    for (let i = 0; i < video.played.length; i++) watched += video.played.end(i) - video.played.start(i);
    // Opening a page or seeking alone does not count as a view.
    if (watched < 5 && !(video.ended && watched > 0)) return;
    pending = true;
    try {
      const response = await fetch("/browse/youtube/history", {
        method: "POST", credentials: "same-origin", redirect: "error",
        body: new URLSearchParams({csrf: node.dataset.csrf, op: "add", v: node.dataset.video})
      });
      if (response.status !== 204) throw new Error("history unavailable");
      saved = true;
      status.textContent = "Saved to YouTube history.";
    } catch (_) {
      nextAttempt = Date.now() + 15000;
      status.textContent = "History could not be saved. Playback is unaffected.";
    } finally {
      pending = false;
    }
  }
  video.addEventListener("timeupdate", record);
  video.addEventListener("ended", record);
})();
