'use strict';
const accountMenu = document.getElementById('session-account');
if (accountMenu) {
  document.addEventListener('click', event => {
    if (accountMenu.open && !accountMenu.contains(event.target)) accountMenu.open = false;
  });
  document.addEventListener('keydown', event => {
    if (event.key === 'Escape' && accountMenu.open) {
      accountMenu.open = false;
      accountMenu.querySelector('summary').focus();
    }
  });
}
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
function playMedia(player, url, title) {
  for (const id of ['audio-player', 'video-player']) {
    const other = document.getElementById(id);
    if (other && other !== player && !other.hidden) { other.pause(); other.removeAttribute('src'); other.load(); other.hidden = true; }
  }
  player.hidden = false;
  const label = document.getElementById('now-playing'); if (label) label.textContent = title; player.src = url; player.play().catch(() => say('The browser could not play this media.'));
  player.scrollIntoView({block:'nearest'});
  updateLyricsTrack(player, url);
}
document.querySelectorAll('a[data-play]').forEach(a => a.addEventListener('click', e => {
  const player = document.getElementById(a.dataset.player); if (!player) return;
  e.preventDefault();
  playMedia(player, a.dataset.play, a.dataset.title);
}));

// Browser sessions use clean URLs; legacy playback still needs signed links.
function validQueueAudioURL(url, origin, sessionMode) {
  return url.origin === origin && !url.username && !url.password && !url.hash &&
    url.pathname.startsWith('/browse/audio/') &&
    (sessionMode ? !url.search : url.searchParams.has('grant'));
}

// Page-local queue only: no stored history, no persistent signed links.
const queueList = document.getElementById('queue-list');
const audio = document.getElementById('audio-player');
if (queueList && audio) {
  const queue = [];
  const next = document.getElementById('queue-next');
  const clear = document.getElementById('queue-clear');
  const status = document.getElementById('queue-status');
  function renderQueue() {
    queueList.replaceChildren();
    queue.forEach((track, i) => {
      const row = document.createElement('li');
      const content = document.createElement('div');
      content.className = 'queue-row';
      const title = document.createElement('span');
      title.textContent = track.title;
      content.append(title);
      const remove = document.createElement('button');
      remove.type = 'button'; remove.textContent = 'Remove';
      remove.className = 'queue-remove';
      remove.setAttribute('aria-label', 'Remove ' + track.title);
      remove.addEventListener('click', () => { queue.splice(i, 1); renderQueue(); });
      content.append(remove); row.append(content); queueList.append(row);
    });
    next.disabled = clear.disabled = queue.length === 0;
    status.textContent = queue.length ? `${queue.length} track(s) queued.` : 'Queue is empty.';
  }
  function playNext() {
    if (!queue.length) return;
    const track = queue.shift(); renderQueue();
    playMedia(audio, track.url, track.title);
  }
  const buttons = [...document.querySelectorAll('button.queue-add')];
  function addTrack(button) {
    try {
      const url = new URL(button.dataset.queueUrl, location.origin);
      if (!validQueueAudioURL(url, location.origin, Boolean(document.getElementById('session-account')))) throw new Error('Invalid audio URL');
      if (queue.length >= 100) { status.textContent = 'Queue limit reached (100 tracks).'; return; }
      queue.push({url: url.href, title: button.dataset.queueTitle}); renderQueue();
    } catch (_) { status.textContent = 'Could not queue this track.'; }
  }
  buttons.forEach(button => button.addEventListener('click', () => addTrack(button)));
  const addAlbum = document.getElementById('queue-album');
  if (addAlbum) addAlbum.addEventListener('click', () => {
    for (const button of buttons) {
      if (queue.length >= 100) { status.textContent = 'Queue limit reached (100 tracks).'; break; }
      addTrack(button);
    }
  });
  const startRadio = document.getElementById('queue-radio');
  if (startRadio) startRadio.addEventListener('click', () => {
    queue.length = 0;
    for (const button of buttons) {
      if (queue.length >= 100) break;
      addTrack(button);
    }
    renderQueue();
    playNext();
  });
  next.addEventListener('click', playNext);
  clear.addEventListener('click', () => { queue.length = 0; renderQueue(); });
  audio.addEventListener('ended', playNext);
  audio.addEventListener('error', () => { status.textContent = 'Audio unavailable. Use Play next to continue.'; });
  renderQueue();
}

// Load lyrics only when the listener opens the panel. Never render remote
// strings as markup, and cancel stale requests on track/queue changes.
let lyricsTrack = '', lyricsController = null, lyricRows = [], lyricsSynced = false, activeLine = -1;
let lyricsPanel, lyricsStatus, lyricsList;
if (audio) {
  lyricsPanel = document.createElement('details'); lyricsPanel.className = 'lyrics-panel'; lyricsPanel.hidden = true;
  const summary = document.createElement('summary'); summary.textContent = 'Lyrics';
  lyricsStatus = document.createElement('p'); lyricsStatus.className = 'lyrics-status'; lyricsStatus.setAttribute('role','status');
  lyricsList = document.createElement('div'); lyricsList.className = 'lyrics-list';
  lyricsPanel.append(summary, lyricsStatus, lyricsList); audio.after(lyricsPanel);
  lyricsPanel.addEventListener('toggle', () => { if (lyricsPanel.open) loadLyrics(); else if (lyricsController) lyricsController.abort(); });
  audio.addEventListener('timeupdate', highlightLyrics); audio.addEventListener('seeked', highlightLyrics);
}
function updateLyricsTrack(player, mediaURL) {
  if (!lyricsPanel) return;
  if (lyricsController) lyricsController.abort();
  lyricsTrack = ''; lyricRows = []; activeLine = -1; lyricsSynced = false; lyricsList.replaceChildren();
  if (player !== audio) { lyricsPanel.hidden = true; return; }
  try {
    const url = new URL(mediaURL, location.origin);
    if (url.origin !== location.origin || !url.pathname.startsWith('/browse/audio/')) throw Error('invalid track');
    lyricsTrack = decodeURIComponent(url.pathname.slice('/browse/audio/'.length));
    if (!lyricsTrack || lyricsTrack.includes('/')) throw Error('invalid track');
    lyricsPanel.hidden = false; lyricsStatus.textContent = 'Open to load lyrics.';
    if (lyricsPanel.open) loadLyrics();
  } catch (_) { lyricsPanel.hidden = true; }
}
async function loadLyrics() {
  if (!lyricsTrack || !lyricsPanel.open) return;
  if (lyricsController) lyricsController.abort();
  const controller = new AbortController(); lyricsController = controller;
  lyricsList.replaceChildren(); lyricRows = []; activeLine = -1; lyricsSynced = false;
  lyricsStatus.textContent = 'Loading lyrics…';
  try {
    const response = await fetch('/browse/music?' + new URLSearchParams({kind:'lyrics',id:lyricsTrack}), {signal:controller.signal,cache:'no-store',credentials:'same-origin'});
    if (!response.ok) throw Error('unavailable');
    const data = await response.json();
    if (controller.signal.aborted) return;
    if (!Array.isArray(data.lines) || !data.lines.length) {lyricsStatus.textContent='No lyrics available.';return;}
    lyricsSynced = data.synced === true;
    for (const line of data.lines) {
      const element = document.createElement('p'); element.textContent = line.value;
      if (lyricsSynced && Number.isFinite(line.start)) {
        const button = document.createElement('button'); button.type='button';button.textContent=line.value || '♪';
        button.addEventListener('click',()=>{audio.currentTime=line.start/1000;}); element.replaceChildren(button);
      }
      lyricsList.append(element); lyricRows.push({element,start:line.start});
    }
    lyricsStatus.textContent = (lyricsSynced?'Synchronized lyrics':'Plain lyrics') + (data.source?' · '+data.source:''); highlightLyrics();
  } catch (_) { if (!controller.signal.aborted) lyricsStatus.textContent='Lyrics unavailable.'; }
}
function highlightLyrics() {
  if (!lyricsPanel || !lyricsPanel.open || !lyricsSynced) return;
  let next = -1; const ms = audio.currentTime * 1000;
  for (let i=0;i<lyricRows.length && lyricRows[i].start<=ms;i++) next=i;
  if (next===activeLine) return;
  if (activeLine>=0) lyricRows[activeLine].element.classList.remove('lyric-active');
  activeLine=next;
  if (next>=0) {
    const element=lyricRows[next].element; element.classList.add('lyric-active');
    const box=lyricsList.getBoundingClientRect(), row=element.getBoundingClientRect();
    lyricsList.scrollTop += row.top-box.top-(box.height-row.height)/2;
  }
}
