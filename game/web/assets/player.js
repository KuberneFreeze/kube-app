import { Field, connect, socketURL, roundPhase, clockText } from './game.js';

const $ = (id) => document.getElementById(id);
const field = new Field($('field'));
const url = new URL(location.href);

// The token keeps the same name and score after a reload.
let token = sessionStorage.getItem('token');
if (!token) {
  token = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
  sessionStorage.setItem('token', token);
}
let code = (url.searchParams.get('c') || sessionStorage.getItem('code') || '').toUpperCase();
let link = null;
let status = 'connecting';
let score = 0;
let board = [];

function askCode(text) {
  if (text) $('entry-text').textContent = text;
  $('entry').hidden = false;
}

function start() {
  $('entry').hidden = true;
  link?.stop();
  link = connect(() => socketURL(`/ws?c=${encodeURIComponent(code)}&k=${token}`), {
    onStatus(next) {
      status = next;
      if (next === 'open') sessionStorage.setItem('code', code);
      if (next === 'code') {
        sessionStorage.removeItem('code');
        askCode('Ce code n’est plus valable. Scanne à nouveau le QR code, ou tape le code affiché dessous.');
      }
    },
    onMessage(message) {
      if (message.m === 'hello') {
        field.me = message.id;
        $('name').textContent = message.n;
        if (firing) link.send({ f: true });
      }
      if (message.m === 'state') {
        field.setState(message);
        score = message.score;
        board = message.board || [];
      }
      if (message.m === 'f') field.setCannons(message.e);
      if (message.m === 'ev') {
        field.event(message.e);
        if (message.e.k === 'kill' && message.e.p === field.me) navigator.vibrate?.(60);
      }
    },
  });
}

$('entry-form').addEventListener('submit', (event) => {
  event.preventDefault();
  code = $('code').value.trim().toUpperCase();
  start();
});
if (code) start(); else askCode();

// --- Controls: one finger aims and fires, or the arrows and the space bar ---
let x = 500;
let firing = false;
let sent = 0;
let pending = false;

function aim(next) {
  x = Math.max(0, Math.min(1000, next));
  const wait = 40 - (performance.now() - sent);
  if (wait <= 0) { sent = performance.now(); link?.send({ x: Math.round(x) }); return; }
  if (!pending) {
    pending = true;
    setTimeout(() => { pending = false; sent = performance.now(); link?.send({ x: Math.round(x) }); }, wait);
  }
}
function fire(on) {
  if (firing !== on) { firing = on; link?.send({ f: on }); }
}

const pad = $('game');
const follow = (event) => aim((event.clientX / innerWidth) * 1000);
pad.addEventListener('pointerdown', (event) => { event.preventDefault(); follow(event); fire(true); });
pad.addEventListener('pointermove', (event) => { if (firing || event.pointerType === 'mouse') follow(event); });
for (const name of ['pointerup', 'pointercancel']) addEventListener(name, () => fire(false));

const keys = new Set();
addEventListener('keydown', (event) => {
  if (!$('entry').hidden) return;
  if (['ArrowLeft', 'ArrowRight', ' '].includes(event.key)) event.preventDefault();
  keys.add(event.key);
  if (event.key === ' ') fire(true);
});
addEventListener('keyup', (event) => { keys.delete(event.key); if (event.key === ' ') fire(false); });
addEventListener('blur', () => { keys.clear(); fire(false); });
setInterval(() => {
  const direction = keys.has('ArrowRight') - keys.has('ArrowLeft');
  if (direction) aim(x + direction * 36);
}, 40);

// The phone must not go to sleep during a game.
const stayAwake = () => navigator.wakeLock?.request('screen').catch(() => {});
document.addEventListener('visibilitychange', () => { if (!document.hidden) stayAwake(); });
pad.addEventListener('pointerup', stayAwake, { once: true });

// --- Messages ------------------------------------------------------------------
function show(headline, detail = '') {
  $('message').hidden = !headline && !detail;
  if ($('headline').textContent !== headline) $('headline').textContent = headline;
  if ($('detail').textContent !== detail) $('detail').textContent = detail;
}

setInterval(() => {
  const [phase, seconds] = roundPhase(field.round, field.now());
  const frozen = phase === 'running' && Boolean(field.cannons.get(field.me)?.z);
  pad.classList.toggle('frozen', frozen);
  $('score').textContent = score;
  $('time').textContent = phase === 'running' ? clockText(seconds) : '';
  if (status === 'connecting') show('', 'Connexion…');
  else if (status === 'full') show('Complet', 'Il n’y a plus de place. Nouvel essai dans quelques secondes.');
  else if (status === 'lost') show('', 'Connexion perdue. Nouvel essai…');
  else if (frozen) show('Gelé !', 'Une bombe t’a touché.');
  else if (phase === 'waiting') show('Prêt', 'La partie se lance depuis le grand écran.');
  else if (phase === 'countdown') show(String(seconds), 'Trois tirs pour détruire un pod.');
  else if (phase === 'over') {
    const rank = board.findIndex((line) => line.id === field.me) + 1;
    show(`${score} points`, rank ? `Tu finis ${rank === 1 ? '1er' : `${rank}e`}. Garde cette page ouverte pour la prochaine partie.` : 'Garde cette page ouverte pour la prochaine partie.');
  } else show('');
}, 100);
