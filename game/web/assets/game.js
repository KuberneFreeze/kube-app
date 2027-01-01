// Shared by the phone and the big screen: connection, clock, drawing.
// The constants and formation() mirror internal/game/rules.go.

export const WIDTH = 1000;
export const HEIGHT = 800;
const CANNON_Y = 740;
const SHOT_SPEED = 900;
const BOMB_SPEED = 330;
const HITS_TO_KILL = 3;

// One colour per node, in the order of their names.
const NODE_COLORS = ['#ffd23f', '#6ff2e0', '#ff8fa3', '#c6a6ff'];
const SNOW = '#f2f7ff';
const ICE = '#a9c6ff';

const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;

function formation(t) {
  const phase = (t % 9000) / 9000;
  const triangle = 4 * Math.abs(phase - 0.5) - 1;
  return [110 * triangle, 18 * Math.sin((2 * Math.PI * (t % 4000)) / 4000)];
}

function slotPosition(slot, t) {
  const [dx, dy] = formation(t);
  return [200 + 200 * (slot % 4) + dx, 110 + 120 * Math.floor(slot / 4) + dy];
}

// --- Creatures: drawn from the pod name, so a new pod is a new creature ------

// Left half of each row, from the outside to the middle column.
const HEADS = [
  ['..#...', '...#..', '..####'],
  ['.....#', '....##', '..####'],
  ['....##', '.#####', '######'],
  ['#..#..', '#.####', '######'],
  ['..##..', '...##.', '.#####'],
  ['.#....', '.##..#', '..####'],
];
const BODIES = [
  ['.##.##', '######'],
  ['###..#', '######'],
  ['##.###', '######'],
  ['###.##', '#.####'],
];
const LEGS = [
  [['.#####', '..#...', '.#....'], ['.#####', '.#....', '..#...']],
  [['..#..#', '.#.##.', '#.#...'], ['..#..#', '..#.##', '.#.#..']],
  [['#.####', '#.#...', '...##.'], ['..####', '.##...', '#..#..']],
  [['...##.', '..##.#', '##....'], ['...##.', '..##.#', '..##..']],
];

function hash(text) {
  let h = 2166136261;
  for (let i = 0; i < text.length; i++) h = Math.imul(h ^ text.charCodeAt(i), 16777619);
  return h >>> 0;
}

const creatures = new Map();
function creature(name) {
  if (!creatures.has(name)) {
    if (creatures.size > 200) creatures.clear();
    const h = hash(name);
    const head = HEADS[h % HEADS.length];
    const body = BODIES[(h >>> 8) % BODIES.length];
    const legs = LEGS[(h >>> 16) % LEGS.length];
    const frames = legs.map((leg) => {
      const pixels = [];
      [...head, ...body, ...leg].forEach((row, y) => {
        for (let x = 0; x < 11; x++) {
          if (row[x < 6 ? x : 10 - x] === '#') pixels.push([x, y, hash(name + x + ',' + y) % 100]);
        }
      });
      return pixels;
    });
    creatures.set(name, frames);
  }
  return creatures.get(name);
}

const CANNON = ['.....#', '....##', '....##', '.#####', '######', '######'];

// --- Game state and drawing ---------------------------------------------------

export class Field {
  constructor(canvas, { names = false } = {}) {
    this.canvas = canvas;
    this.ctx = canvas.getContext('2d');
    this.names = names;
    this.me = null;
    this.offset = null;
    this.pods = [];
    this.seen = new Map();
    this.cannons = new Map();
    this.shots = new Map();
    this.bombs = [];
    this.sparks = [];
    this.nodes = [];
    this.round = { id: '' };
    this.snow = Array.from({ length: calm ? 0 : 46 }, (_, i) => ({ x: hash('x' + i) % 1000, y: hash('y' + i) % 800, v: 8 + (i % 5) * 5 }));
    new ResizeObserver(() => this.resize()).observe(canvas);
    this.resize();
    const loop = () => { this.draw(); requestAnimationFrame(loop); };
    requestAnimationFrame(loop);
  }

  resize() {
    const box = this.canvas.getBoundingClientRect();
    const ratio = Math.min(devicePixelRatio || 1, 2);
    this.canvas.width = Math.max(1, box.width * ratio);
    this.canvas.height = Math.max(1, box.height * ratio);
    this.ratio = ratio;
  }

  // The smallest delay seen between the server clock and ours is the best one.
  sync(t) {
    const offset = performance.now() - t;
    this.offset = this.offset === null || Math.abs(offset - this.offset) > 1000 ? offset : Math.min(offset, this.offset + 0.05);
  }

  now() { return this.offset === null ? 0 : performance.now() - this.offset; }

  color(node) {
    const index = this.nodes.indexOf(node);
    return index < 0 ? ICE : NODE_COLORS[index % NODE_COLORS.length];
  }

  setState(state) {
    this.sync(state.t);
    if (state.round.id !== this.round.id) { this.shots.clear(); this.bombs = []; }
    this.round = state.round;
    for (const pod of state.pods) {
      if (pod.o && !this.nodes.includes(pod.o)) { this.nodes.push(pod.o); this.nodes.sort(); }
      if (!this.seen.has(pod.u)) this.seen.set(pod.u, { at: performance.now(), ready: pod.r ? 0 : null });
      const seen = this.seen.get(pod.u);
      if (pod.r && seen.ready === null) seen.ready = performance.now();
    }
    const alive = new Set(state.pods.map((p) => p.u));
    for (const uid of this.seen.keys()) if (!alive.has(uid)) this.seen.delete(uid);
    this.pods = state.pods;
  }

  setCannons(frame) {
    this.sync(frame.t);
    const present = new Set();
    for (const c of frame.p || []) {
      present.add(c.id);
      const known = this.cannons.get(c.id);
      if (known) Object.assign(known, { to: c.x, z: c.z, n: c.n, b: c.b });
      else this.cannons.set(c.id, { x: c.x, to: c.x, z: c.z, n: c.n, b: c.b });
    }
    for (const id of this.cannons.keys()) if (!present.has(id)) this.cannons.delete(id);
  }

  event(e) {
    if (e.k === 'shot') this.shots.set(e.id, e);
    if (e.k === 'bomb') this.bombs.push(e);
    if (e.k === 'hit') {
      this.shots.delete(e.id);
      const pod = this.pods.find((p) => p.u === e.u);
      if (pod) {
        pod.h = e.h || 0;
        if (e.h % HITS_TO_KILL === 0) this.shatter(pod, e);
      }
    }
    if (e.k === 'kill') {
      const pod = this.pods.find((p) => p.u === e.u);
      if (pod && !pod.dead) this.shatter(pod, e);
    }
  }

  shatter(pod, e) {
    pod.dead = true;
    const [cx, cy] = slotPosition(pod.s, this.now());
    const color = this.color(pod.o);
    const born = performance.now();
    if (!calm) {
      for (const [x, y, r] of creature(pod.n)[0]) {
        const angle = Math.atan2(y - 3.5, x - 5) + (r - 50) / 120;
        const speed = 90 + r * 2.4;
        this.sparks.push({ x: cx + (x - 5) * 9, y: cy + (y - 3.5) * 9, vx: Math.cos(angle) * speed, vy: Math.sin(angle) * speed - 60, born, color: r % 3 ? color : SNOW });
      }
    }
    if (e.p === this.me) this.sparks.push({ x: cx, y: cy, vx: 0, vy: -50, born, text: '+100' });
  }

  draw() {
    const { ctx, canvas } = this;
    const sx = canvas.width / WIDTH;
    const sy = canvas.height / HEIGHT;
    const unit = Math.min(sx, sy);
    const t = this.now();
    const clock = performance.now();
    const px = (x) => Math.round(x * sx);
    const py = (y) => Math.round(y * sy);
    ctx.clearRect(0, 0, canvas.width, canvas.height);

    ctx.fillStyle = 'rgba(169, 198, 255, 0.35)';
    for (const flake of this.snow) {
      const size = Math.ceil(4 * unit);
      ctx.fillRect(px(flake.x), py((flake.y + (clock / 1000) * flake.v) % HEIGHT), size, size);
    }
    ctx.fillStyle = 'rgba(169, 198, 255, 0.5)';
    ctx.fillRect(0, py(CANNON_Y + 34), canvas.width, Math.max(1, Math.round(3 * unit)));

    for (const pod of this.pods) this.drawPod(pod, t, clock, px, py, unit);

    ctx.fillStyle = SNOW;
    for (const [id, shot] of this.shots) {
      const y = CANNON_Y - 30 - (SHOT_SPEED * (t - shot.t)) / 1000;
      if (y < -20 || this.covered(shot.x, y, t)) { this.shots.delete(id); continue; }
      ctx.fillStyle = shot.p === this.me ? SNOW : ICE;
      ctx.fillRect(px(shot.x) - Math.ceil(3 * unit), py(y), Math.ceil(6 * unit), Math.ceil(24 * unit));
    }

    ctx.fillStyle = '#ffffff';
    this.bombs = this.bombs.filter((bomb) => {
      const y = bomb.y + (BOMB_SPEED * (t - bomb.t)) / 1000;
      if (y > CANNON_Y + 20) return false;
      const size = Math.ceil(7 * unit);
      const sway = Math.floor(t / 120) % 2 ? 1 : -1;
      for (let i = 0; i < 4; i++) ctx.fillRect(px(bomb.x) + (i % 2 ? sway : -sway) * size * 0.5 - size / 2, py(y) - i * size, size, size);
      return true;
    });

    for (const [id, c] of this.cannons) {
      c.x += (c.to - c.x) * 0.45;
      if (id !== this.me) this.drawCannon(c, false, px, py, unit);
    }
    const mine = this.cannons.get(this.me);
    if (mine) this.drawCannon(mine, true, px, py, unit);

    this.sparks = this.sparks.filter((s) => {
      const age = (clock - s.born) / 1000;
      if (age > 0.9) return false;
      ctx.globalAlpha = 1 - age / 0.9;
      const x = px(s.x + s.vx * age);
      const y = py(s.y + s.vy * age + (s.text ? 0 : 260 * age * age));
      if (s.text) {
        ctx.fillStyle = SNOW;
        ctx.font = `600 ${Math.max(44 * unit, 20 * this.ratio)}px Pixelify`;
        ctx.textAlign = 'center';
        ctx.fillText(s.text, x, y);
      } else {
        ctx.fillStyle = s.color;
        ctx.fillRect(x, y, Math.ceil(8 * unit), Math.ceil(8 * unit));
      }
      return true;
    });
    ctx.globalAlpha = 1;
  }

  covered(x, y, t) {
    return this.pods.some((pod) => {
      if (!pod.r || pod.dead || pod.s < 0) return false;
      const [cx, cy] = slotPosition(pod.s, t);
      return Math.abs(x - cx) <= 50 && Math.abs(y - cy) <= 30;
    });
  }

  drawPod(pod, t, clock, px, py, unit) {
    if (pod.dead || pod.s < 0) return;
    const { ctx } = this;
    const seen = this.seen.get(pod.u);
    const [x, y] = slotPosition(pod.s, t);
    const size = Math.max(1, Math.round(9 * unit));
    const left = px(x) - size * 5.5;
    const top = py(y) - size * 4;
    const frames = creature(pod.n);
    const pixels = frames[Math.floor(t / 600) % 2];

    // A new pod freezes into place pixel by pixel, then takes the colour of its node.
    const shown = pod.r ? 100 : Math.min(85, ((clock - seen.at) / 1800) * 85);
    const wounds = pod.r ? [0, 22, 48][(pod.h || 0) % HITS_TO_KILL] : 0;
    const flash = pod.r && seen.ready && clock - seen.ready < 180;
    ctx.fillStyle = flash ? '#ffffff' : pod.r ? this.color(pod.o) : ICE;
    for (const [cx, cy, r] of pixels) {
      if (r >= shown || r < wounds) continue;
      ctx.fillRect(left + cx * size, top + cy * size, size, size);
    }
    ctx.font = `400 ${Math.max(17 * unit, 10.5 * this.ratio)}px Atkinson`;
    ctx.textAlign = 'center';
    ctx.fillStyle = pod.r ? SNOW : ICE;
    ctx.fillText(pod.n.split('-').pop(), px(x), top + size * 8 + Math.max(20 * unit, 12 * this.ratio));
  }

  drawCannon(c, mine, px, py, unit) {
    const { ctx } = this;
    const size = Math.max(1, Math.round((mine ? 6.5 : 5.5) * unit));
    const left = px(c.x) - size * 5.5;
    const top = py(CANNON_Y) - size * 3;
    ctx.globalAlpha = c.b ? 0.45 : 1;
    ctx.fillStyle = c.z ? '#4f78d8' : mine ? '#ffffff' : ICE;
    CANNON.forEach((row, y) => {
      for (let x = 0; x < 11; x++) if (row[x < 6 ? x : 10 - x] === '#') ctx.fillRect(left + x * size, top + y * size, size, size);
    });
    if (this.names && !c.b) {
      ctx.font = `700 ${Math.max(16 * unit, 11 * this.ratio)}px Atkinson`;
      ctx.textAlign = 'center';
      ctx.fillStyle = SNOW;
      ctx.fillText(c.n, px(c.x), py(CANNON_Y - 32));
    }
    ctx.globalAlpha = 1;
  }
}

// --- Connection ----------------------------------------------------------------

// connect keeps a WebSocket open: when a server stops (scale down, update), the
// browser moves to another one by itself.
export function connect(url, { onMessage, onStatus }) {
  let socket;
  let delay = 300;
  let stopped = false;
  const open = () => {
    socket = new WebSocket(url());
    socket.onmessage = (message) => {
      const data = JSON.parse(message.data);
      if (data.m === 'hello') { delay = 300; onStatus('open'); }
      onMessage(data);
    };
    socket.onclose = (event) => {
      if (stopped) return;
      if (event.code === 4001) { onStatus('code'); return; }
      onStatus(event.code === 4002 ? 'full' : 'lost');
      setTimeout(open, delay * (0.7 + Math.random() * 0.6));
      delay = Math.min(delay * 2, 4000);
    };
  };
  open();
  return {
    send(message) { if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(message)); },
    stop() { stopped = true; socket.close(); },
  };
}

export const socketURL = (path) => `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}${path}`;

// roundPhase tells where the game is: waiting, countdown, running or over.
export function roundPhase(round, now) {
  if (!round.id) return ['waiting', 0];
  if (now < round.start) return ['countdown', Math.ceil((round.start - now) / 1000)];
  if (now < round.end) return ['running', Math.ceil((round.end - now) / 1000)];
  return ['over', 0];
}

export const clockText = (seconds) => `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
