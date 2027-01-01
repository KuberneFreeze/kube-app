import { Field, connect, socketURL, roundPhase, clockText } from './game.js';

const $ = (id) => document.getElementById(id);
const field = new Field($('field'), { names: true });
let state = null;
let lost = false;

const link = connect(() => socketURL('/screen/ws'), {
  onStatus(status) { lost = status !== 'open'; },
  onMessage(message) {
    if (message.m === 'state') { state = message; field.setState(message); render(); }
    if (message.m === 'f') field.setCannons(message.e);
    if (message.m === 'ev') { field.event(message.e); feed(message.e); }
  },
});

const seconds = (ms) => `${(ms / 1000).toFixed(1).replace('.', ',')} s`;
const plural = (n, word) => `${n} ${word}${n > 1 ? 's' : ''}`;

const short = (pod) => pod.split('-').pop();

function item(text, className) {
  const li = document.createElement('li');
  if (className) li.className = className;
  li.textContent = text;
  return li;
}

function feed(event) {
  let li = null;
  if (event.k === 'kill') li = item(`${event.n} a détruit ${short(event.pod)}`);
  if (event.k === 'born') li = item(`Kubernetes a créé ${short(event.pod)}${event.ms ? ` en ${seconds(event.ms)}` : ''}`, 'repair');
  if (!li) return;
  $('feed').prepend(li);
  while ($('feed').children.length > 14) $('feed').lastChild.remove();
}

let code = '';
function render() {
  if (state.code && state.code !== code) {
    code = state.code;
    $('code').textContent = code;
    $('qr').src = `/screen/qr.png?c=${code}`;
  }
  const servers = state.servers || [];
  const players = servers.reduce((sum, server) => sum + server.p, 0);
  const bots = Math.min(state.bots, players);
  $('players').textContent = `${plural(players - bots, 'joueur')}${bots ? ` et ${plural(bots, 'bot')}` : ''} sur ${plural(servers.length, 'serveur')}`;
  $('kills').textContent = state.kills
    ? `${plural(state.kills, 'pod')} ${state.kills > 1 ? 'détruits' : 'détruit'}${state.repair ? `, recréés en ${seconds(state.repair)}` : ''}`
    : 'Aucun pod détruit';
  if (document.activeElement !== $('bots')) $('bots').value = String(state.bots);

  const lines = (state.board || []).slice(0, 8).map((line) => {
    const li = document.createElement('li');
    const name = document.createElement('span');
    const points = document.createElement('span');
    name.textContent = line.n;
    points.textContent = line.s;
    points.className = 'points';
    li.append(name, points);
    return li;
  });
  $('board').replaceChildren(...(lines.length ? lines : [item('Personne n’a encore marqué.', 'empty')]));

  const nodes = [...new Set([...field.nodes, ...servers.map((s) => s.o)])].filter(Boolean).sort();
  $('nodes').replaceChildren(...nodes.map((node) => {
    const box = document.createElement('div');
    const title = document.createElement('dt');
    const swatch = document.createElement('span');
    swatch.className = 'swatch';
    swatch.style.background = field.color(node);
    title.append(swatch, node);
    const pods = document.createElement('dd');
    pods.textContent = plural(state.pods.filter((p) => p.o === node).length, 'créature');
    const here = servers.filter((s) => s.o === node).map((server) => {
      const line = document.createElement('dd');
      line.className = 'server';
      line.textContent = `Serveur ${server.n.split('-').pop()} : ${plural(server.p, 'canon')}`;
      return line;
    });
    box.append(title, pods, ...here);
    return box;
  }));
}

setInterval(() => {
  const [phase, left] = roundPhase(field.round, field.now());
  $('title').hidden = phase === 'running' || phase === 'countdown';
  $('count').hidden = phase !== 'countdown';
  $('count').textContent = left;
  $('time').textContent = lost ? 'Reconnexion…' : phase === 'running' ? clockText(left) : phase === 'over' ? 'Terminé' : phase === 'countdown' ? 'Prêts ?' : 'Prêt';
  $('stop').disabled = phase === 'waiting' || phase === 'over';
}, 100);

$('start').addEventListener('click', () => link.send({ c: 'start', n: 90 }));
$('stop').addEventListener('click', () => link.send({ c: 'stop' }));
$('bots').addEventListener('change', (event) => { link.send({ c: 'bots', n: Number(event.target.value) }); event.target.blur(); });
$('new-code').addEventListener('click', () => link.send({ c: 'code' }));
