'use strict';
const statusElement = document.getElementById('cast-status');
const say = (s) => { if (statusElement) statusElement.textContent = s; };
const enable = (ready) => document.querySelectorAll('button.cast').forEach(b => b.disabled = !ready);
let ctx = null, timer;
let sdkBlocked = false;
function updateCastState() {
  const state = ctx.getCastState(), states = cast.framework.CastState;
  enable(state === states.NOT_CONNECTED || state === states.CONNECTED);
  switch (state) {
    case states.NO_DEVICES_AVAILABLE: say('Cast SDK ready — no compatible receivers found. Check Chrome’s Cast menu and your LAN.'); break;
    case states.NOT_CONNECTED: say('Cast receivers available. Choose a file to cast.'); break;
    case states.CONNECTING: say('Connecting to Cast receiver…'); break;
    case states.CONNECTED: say('Cast receiver connected. Choose a file to play.'); break;
    default: say('Cast SDK ready — waiting for receiver discovery.');
  }
}
window.__onGCastApiAvailable = (available) => {
  clearTimeout(timer);
  if (!available) { enable(false); if (!sdkBlocked) say('Cast API unavailable. Try desktop Google Chrome with casting enabled.'); return; }
  try {
    ctx = cast.framework.CastContext.getInstance();
    ctx.setOptions({receiverApplicationId: chrome.cast.media.DEFAULT_MEDIA_RECEIVER_APP_ID, autoJoinPolicy: chrome.cast.AutoJoinPolicy.ORIGIN_SCOPED});
    ctx.addEventListener(cast.framework.CastContextEventType.CAST_STATE_CHANGED, updateCastState);
    updateCastState();
  } catch (error) {
    ctx = null; enable(false);
    console.warn('Directfin Cast initialization failed', error && error.name);
    if (!sdkBlocked) say('Cast SDK loaded but initialization failed (' + (error && error.name || 'Error') + '). Check the browser developer console.');
  }
};
enable(false);
if (window.isSecureContext) {
  say('Secure origin — loading Google Cast SDK…');
  document.addEventListener('securitypolicyviolation', event => {
    if (!ctx && /^(script|frame|connect)-src/.test(event.effectiveDirective || '')) {
      sdkBlocked = true;
      say('Cast initialization blocked by content security policy (' + event.effectiveDirective + '). Check the developer console.');
    }
  });
  const script = document.createElement('script');
  script.src = 'https://www.gstatic.com/cv/js/sender/v1/cast_sender.js?loadCastFramework=1';
  script.onerror = () => { clearTimeout(timer); if (!sdkBlocked) say('Could not load Google Cast SDK. Check internet access and browser content blocking.'); };
  timer = setTimeout(() => { if (!ctx && !sdkBlocked) say('Cast SDK did not initialize. Check desktop Chrome’s Cast menu and the developer console.'); }, 15000);
  document.head.appendChild(script);
} else { say('Cast disabled — insecure HTTP origin. Use localhost on the server PC, or trusted HTTPS.'); }
// Only print safe error codes and origins, never bearer URLs or raw SDK errors.
function safeCode(error) {
  const value = typeof error === 'string' ? error : error && (error.code || error.name);
  return typeof value === 'string' && /^[a-zA-Z0-9_-]{1,80}$/.test(value) ? value : 'unknown';
}
function receiverURL(button) {
  const u = new URL(button.dataset.url);
  if (!['http:', 'https:'].includes(u.protocol) || !['/browse/media/', '/browse/audio/', '/browse/cast-receiver/movie/', '/browse/cast-receiver/episode/', '/browse/cast-receiver/local-audio/', '/browse/cast-receiver/remote-audio/'].some(prefix => u.pathname.startsWith(prefix)) || !u.searchParams.has('grant')) throw new Error('Invalid media URL');
  return u;
}
document.querySelectorAll('button.cast').forEach(b => b.addEventListener('click', async () => {
  let stage = 'validate media URL', origin = '';
  try {
    if (!ctx) return;
    const u = receiverURL(b); origin = u.origin;
    stage = 'connect receiver';
    if (!ctx.getCurrentSession()) await ctx.requestSession();
    const session = ctx.getCurrentSession();
    if (!session) throw new Error('No receiver selected');
    stage = 'construct media request';
    const media = new chrome.cast.media.MediaInfo(u.href, b.dataset.type);
    media.contentUrl = u.href;
    media.streamType = chrome.cast.media.StreamType.BUFFERED;
    if (['/browse/audio/', '/browse/cast-receiver/local-audio/', '/browse/cast-receiver/remote-audio/'].some(prefix => u.pathname.startsWith(prefix))) {
      media.metadata = new chrome.cast.media.MusicTrackMediaMetadata();
      media.metadata.artist = b.dataset.artist;
      media.metadata.albumName = b.dataset.album;
      media.metadata.albumArtist = b.dataset.albumArtist;
      for (const [key, value] of [['discNumber', b.dataset.disc], ['trackNumber', b.dataset.number]]) {
        if (Number.isInteger(Number(value)) && Number(value) > 0) media.metadata[key] = Number(value);
      }
      if (b.dataset.art) {
        const art = new URL(b.dataset.art);
        if (art.origin === u.origin && ['/browse/cast-art/', '/browse/cast-receiver/local-artwork/', '/browse/cast-receiver/remote-artwork/'].some(prefix => art.pathname.startsWith(prefix)) && art.searchParams.has('grant')) media.metadata.images = [new chrome.cast.Image(art.href)];
      }
    } else {
      media.metadata = new chrome.cast.media.GenericMediaMetadata();
    }
    media.metadata.title = b.dataset.title;
    const request = new chrome.cast.media.LoadRequest(media);
    request.autoplay = true;
    stage = 'load media';
    say('Sending ' + b.dataset.type + ' from ' + origin + ' to Cast receiver…');
    console.info('Directfin Cast load requested', {origin, type: b.dataset.type});
    await session.loadMedia(request);
    say('Media load accepted by receiver. Waiting for playback.');
    const current = session.getMediaSession && session.getMediaSession();
    if (current && current.addUpdateListener) current.addUpdateListener(alive => {
      const state = current.playerState, reason = current.idleReason;
      if (state === 'IDLE' && reason === 'ERROR') say('Receiver playback error. Check media reachability and codecs.');
      else if (state === 'PLAYING') say('Cast receiver playing.');
      console.info('Directfin Cast media state', {alive, state, reason});
    });
  } catch (error) {
    const code = safeCode(error);
    say('Cast failed at ' + stage + ' (' + code + '). Check receiver access and codecs.');
    console.warn('Directfin Cast failure', {stage, code, origin});
  }
}));
