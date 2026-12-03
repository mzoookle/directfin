'use strict';
const say = s => { const el = document.getElementById('cast-status') || document.querySelector('.hint'); if (el) el.textContent = s; };
function receiverURL(button) {
  const u = new URL(button.dataset.url);
  if (!['http:', 'https:'].includes(u.protocol) || !['/browse/media/', '/browse/audio/'].some(prefix => u.pathname.startsWith(prefix)) || !u.searchParams.has('grant')) throw new Error('Invalid media URL');
  return u;
}
document.querySelectorAll('button.copy-cast').forEach(b => b.addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(receiverURL(b).href);
    say('Private signed media URL copied. Test it from another LAN device; do not share it publicly.');
  } catch (_) { say('Could not copy media URL. Check clipboard permissions and secure origin.'); }
}));
document.querySelectorAll('a[data-play]').forEach(a => a.addEventListener('click', e => {
  const player = document.getElementById(a.dataset.player); if (!player) return;
  e.preventDefault();
  for (const id of ['audio-player', 'video-player']) {
    const other = document.getElementById(id);
    if (other && other !== player && !other.hidden) { other.pause(); other.removeAttribute('src'); other.load(); other.hidden = true; }
  }
  player.hidden = false;
  const label = document.getElementById('now-playing'); if (label) label.textContent = a.dataset.title; player.src = a.dataset.play; player.play().catch(() => say('The browser could not play this original file.'));
  player.scrollIntoView({block:'nearest'});
}));
