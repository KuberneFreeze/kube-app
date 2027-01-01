package game

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"time"
)

const (
	tickPeriod     = 33 * time.Millisecond
	refreshPeriod  = 500 * time.Millisecond
	countdownMs    = 3000
	maxConnections = 200 // per server
	maxBots        = 100
	maxRoundSecs   = 300
	outQueue       = 128
)

// Event is what servers tell each other, and then the browsers.
type Event struct {
	Kind    string   `json:"k"` // shot, hit, kill, born, bomb, pos
	From    string   `json:"from,omitempty"`
	ID      string   `json:"id,omitempty"`
	Player  string   `json:"p,omitempty"`
	Name    string   `json:"n,omitempty"`
	X       float64  `json:"x"`
	Y       float64  `json:"y"`
	At      int64    `json:"t"`
	Slot    int      `json:"s"`
	Hits    int      `json:"h,omitempty"`
	UID     string   `json:"u,omitempty"`
	Pod     string   `json:"pod,omitempty"`
	Node    string   `json:"o,omitempty"`
	Ms      int64    `json:"ms,omitempty"`
	Cannons []cannon `json:"pl,omitempty"`
}

type cannon struct {
	ID      string  `json:"id"`
	Name    string  `json:"n"`
	X       float64 `json:"x"`
	Stunned bool    `json:"z,omitempty"`
	Bot     bool    `json:"b,omitempty"`
}

type player struct {
	id, name   string
	x, wanted  float64
	firing     bool
	lastShot   int64
	stunnedEnd int64
	score      int
	// Bots only.
	bot    bool
	victim int
	until  int64
}

type shot struct {
	id, player, name string
	x                float64
	at               int64
}

type bomb struct {
	x, y float64
	at   int64
}

type enemy struct {
	Pod
	slot     int
	hits     int
	dyingEnd int64 // the pod is queued for deletion: shots go through it
}

// client is one WebSocket: a phone (with a cannon) or a big screen.
type client struct {
	out    chan []byte
	closed bool
	player *player // nil for a big screen
}

// Hub runs the game of one server. Its state belongs to the goroutine of Run:
// everything else goes through the calls channel.
type Hub struct {
	store  *Store
	fleet  Fleet
	info   ServerInfo
	now    func() int64
	calls  chan func()
	jobs   chan func(context.Context)
	pods   chan []Pod
	ending chan struct{}

	clients map[*client]bool
	bots    []*player
	shots   []shot
	bombs   []bomb
	enemies map[string]*enemy
	others  map[string]Event // last positions sent by the other servers
	deaths  []int64          // deletions waiting for their replacement
	repairs []int64          // last replacement times, in ms
	shared  Shared
	synced  bool
	tick    int
	period  int64 // last bomb period played
	shotID  int
	round   string
}

func NewHub(store *Store, fleet Fleet, info ServerInfo) *Hub {
	return &Hub{
		store: store, fleet: fleet, info: info,
		now:     func() int64 { return time.Now().UnixMilli() },
		calls:   make(chan func(), 256),
		jobs:    make(chan func(context.Context), 1024),
		pods:    make(chan []Pod, 1),
		ending:  make(chan struct{}),
		clients: map[*client]bool{},
		enemies: map[string]*enemy{},
		others:  map[string]Event{},
	}
}

// Run plays until ctx ends, then asks every browser to reconnect elsewhere.
func (h *Hub) Run(ctx context.Context) error {
	failed := make(chan error, 1)
	go func() {
		if err := h.fleet.Run(ctx, h.offerPods); err != nil {
			failed <- err
		}
	}()
	go h.store.Subscribe(ctx, func(e Event) { h.do(func() { h.receive(e) }) })
	for range 4 {
		go h.work(ctx)
	}
	go h.syncPods(ctx)
	go h.refresh(ctx)
	go h.deletePods(ctx)

	ticker := time.NewTicker(tickPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			close(h.ending)
			for c := range h.clients {
				h.drop(c)
			}
			leave, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			return h.store.Leave(leave, h.info.Name)
		case err := <-failed:
			close(h.ending)
			return err
		case call := <-h.calls:
			call()
		case <-ticker.C:
			h.step(h.now())
		}
	}
}

// do runs f in the goroutine of the hub.
func (h *Hub) do(f func()) {
	select {
	case h.calls <- f:
	case <-h.ending:
	}
}

// later runs f outside the game loop, which never waits for the network.
func (h *Hub) later(f func(context.Context)) {
	select {
	case h.jobs <- f:
	default:
		droppedJobs.Inc()
	}
}

func (h *Hub) work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-h.jobs:
			job(ctx)
		}
	}
}

func (h *Hub) publish(event Event) {
	event.From = h.info.Name
	h.later(func(ctx context.Context) {
		if err := h.store.Publish(ctx, event); err != nil && ctx.Err() == nil {
			slog.Warn("publish", "error", err)
		}
	})
}

// --- Enemies ---------------------------------------------------------------

// offerPods keeps only the latest list.
func (h *Hub) offerPods(pods []Pod) {
	for {
		select {
		case h.pods <- pods:
			return
		default:
			select {
			case <-h.pods:
			default:
			}
		}
	}
}

func (h *Hub) syncPods(ctx context.Context) {
	known := map[string]bool{}
	if uids, err := h.store.KnownPods(ctx); err == nil {
		for _, uid := range uids {
			known[uid] = true
		}
	}
	for {
		var pods []Pod
		select {
		case <-ctx.Done():
			return
		case pods = <-h.pods:
		}
		alive := make([]string, len(pods))
		current := make(map[string]bool, len(pods))
		for i, pod := range pods {
			alive[i] = pod.UID
			current[pod.UID] = true
		}
		var gone []string
		for uid := range known {
			if !current[uid] {
				gone = append(gone, uid)
			}
		}
		slots, err := h.store.Slots(ctx, alive, gone)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("slots", "error", err)
			select { // try again, unless a newer list arrived
			case h.pods <- pods:
			default:
			}
			time.Sleep(time.Second)
			continue
		}
		known = current
		h.do(func() { h.setPods(pods, slots) })
	}
}

func (h *Hub) setPods(pods []Pod, slots map[string]int) {
	now := h.now()
	enemies := make(map[string]*enemy, len(pods))
	for _, pod := range pods {
		e, known := h.enemies[pod.UID]
		if !known {
			e = &enemy{}
		}
		becameReady := pod.Ready && !e.Ready
		e.Pod, e.slot = pod, slots[pod.UID]
		enemies[pod.UID] = e
		if h.synced && becameReady && len(h.deaths) > 0 {
			ms := now - h.deaths[0]
			h.deaths = h.deaths[1:]
			h.repairs = append(h.repairs, ms)
			if len(h.repairs) > 20 {
				h.repairs = h.repairs[1:]
			}
			repairSeconds.Observe(float64(ms) / 1000)
			h.broadcast("ev", Event{Kind: "born", At: now, Slot: e.slot, UID: pod.UID, Pod: pod.Name, Node: pod.Node, Ms: ms})
		}
	}
	h.enemies = enemies
	h.synced = true
	h.sendState()
}

// deletePods removes the pods shot down, at the pace set by the store.
func (h *Hub) deletePods(ctx context.Context) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		k, err := h.store.NextKill(ctx)
		if err != nil || k == nil {
			continue
		}
		at := h.now()
		if err := h.fleet.Delete(ctx, k.UID, k.Pod); err != nil {
			deleteErrors.Inc()
			slog.Warn("delete pod", "pod", k.Pod, "error", err)
			continue
		}
		podsDeleted.Inc()
		name := PlayerName(k.Player)
		slog.Info("pod deleted", "pod", k.Pod, "node", k.Node, "player", name, "round", k.Round)
		_ = h.store.CountKill(ctx)
		event := Event{Kind: "kill", From: h.info.Name, Player: k.Player, Name: name, At: at, Slot: k.Slot, UID: k.UID, Pod: k.Pod, Node: k.Node}
		if err := h.store.Publish(ctx, event); err != nil && ctx.Err() == nil {
			slog.Warn("publish", "error", err)
		}
	}
}

// --- Shared state ----------------------------------------------------------

func (h *Hub) refresh(ctx context.Context) {
	ticker := time.NewTicker(refreshPeriod)
	defer ticker.Stop()
	for {
		now := h.now()
		players := make(chan int, 1)
		h.do(func() { players <- len(h.bots) + h.humans() })
		select {
		case <-ctx.Done():
			return
		case count := <-players:
			info := h.info
			info.Players, info.SeenAt = count, now
			if err := h.store.Announce(ctx, info); err != nil && ctx.Err() == nil {
				slog.Warn("announce", "error", err)
			}
		}
		if shared, err := h.store.Read(ctx, now); err == nil {
			h.do(func() { h.setShared(shared) })
		} else if ctx.Err() == nil {
			slog.Warn("read shared state", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Hub) setShared(shared Shared) {
	h.shared = shared
	if shared.Round.ID != h.round {
		h.round = shared.Round.ID
		h.shots, h.bombs = nil, nil
		for c := range h.clients {
			if c.player != nil {
				c.player.score = 0
			}
		}
	}
	for uid, e := range h.enemies {
		e.hits = shared.Hits[uid]
	}
	h.shareBots()
	playersGauge.WithLabelValues("human").Set(float64(h.humans()))
	playersGauge.WithLabelValues("bot").Set(float64(len(h.bots)))
	h.sendState()
}

func (h *Hub) humans() int {
	n := 0
	for c := range h.clients {
		if c.player != nil {
			n++
		}
	}
	return n
}

// shareBots splits the bots between the servers: a new server takes its share
// as soon as it is listed.
func (h *Hub) shareBots() {
	want := 0
	for i, server := range h.shared.Servers {
		if server.Name == h.info.Name {
			count := len(h.shared.Servers)
			want = h.shared.Bots / count
			if i < h.shared.Bots%count {
				want++
			}
		}
	}
	for len(h.bots) < want {
		id := PlayerID(randomCode(12))
		h.bots = append(h.bots, &player{id: id, name: PlayerName(id), bot: true, x: rand.Float64() * Width, victim: -1})
	}
	h.bots = h.bots[:want]
}

// --- Browsers --------------------------------------------------------------

func (h *Hub) join(token string, screen bool) *client {
	c := &client{out: make(chan []byte, outQueue)}
	joined := make(chan bool, 1)
	h.do(func() {
		if len(h.clients) >= maxConnections {
			joined <- false
			return
		}
		hello := map[string]any{"m": "hello", "t": h.now(), "server": h.info.Name}
		if !screen {
			id := PlayerID(token)
			c.player = &player{id: id, name: PlayerName(id), x: Width / 2, wanted: Width / 2}
			hello["id"], hello["n"] = id, c.player.name
			round := h.shared.Round.ID
			h.later(func(ctx context.Context) { // back after a change of server
				score := h.store.Score(ctx, round, id)
				h.do(func() {
					if h.round == round {
						c.player.score += score
					}
				})
			})
		}
		h.clients[c] = true
		h.send(c, hello)
		h.send(c, h.state(c))
		joined <- true
	})
	select {
	case ok := <-joined:
		if ok {
			return c
		}
	case <-h.ending:
	}
	return nil
}

func (h *Hub) leave(c *client) { h.do(func() { h.drop(c) }) }

func (h *Hub) drop(c *client) {
	delete(h.clients, c)
	if !c.closed {
		c.closed = true
		close(c.out)
	}
}

func (h *Hub) send(c *client, message any) {
	data, err := json.Marshal(message)
	if err != nil {
		slog.Error("encode message", "error", err)
		return
	}
	h.write(c, data)
}

// write drops a browser too slow to follow: it reconnects with a fresh state.
func (h *Hub) write(c *client, data []byte) {
	if c.closed {
		return
	}
	select {
	case c.out <- data:
	default:
		h.drop(c)
	}
}

func (h *Hub) broadcast(kind string, payload any) {
	if len(h.clients) == 0 {
		return
	}
	data, err := json.Marshal(map[string]any{"m": kind, "e": payload})
	if err != nil {
		slog.Error("encode message", "error", err)
		return
	}
	for c := range h.clients {
		h.write(c, data)
	}
}

type enemyState struct {
	UID   string `json:"u"`
	Slot  int    `json:"s"`
	Name  string `json:"n"`
	Node  string `json:"o"`
	Ready bool   `json:"r"`
	Hits  int    `json:"h"`
}

func (h *Hub) state(c *client) map[string]any {
	enemies := make([]enemyState, 0, len(h.enemies))
	for _, e := range h.enemies {
		enemies = append(enemies, enemyState{UID: e.UID, Slot: e.slot, Name: e.Name, Node: e.Node, Ready: e.Ready, Hits: e.hits})
	}
	sort.Slice(enemies, func(i, j int) bool { return enemies[i].Slot < enemies[j].Slot })
	state := map[string]any{
		"m": "state", "t": h.now(), "round": h.shared.Round, "pods": enemies, "board": h.shared.Board,
		"servers": h.shared.Servers, "kills": h.shared.Kills, "bots": h.shared.Bots, "repair": h.averageRepair(),
	}
	if c.player != nil {
		state["score"] = c.player.score
	} else {
		state["code"] = h.shared.Code // only the big screen, behind a login, shows it
	}
	return state
}

func (h *Hub) averageRepair() int64 {
	if len(h.repairs) == 0 {
		return 0
	}
	total := int64(0)
	for _, ms := range h.repairs {
		total += ms
	}
	return total / int64(len(h.repairs))
}

func (h *Hub) sendState() {
	for c := range h.clients {
		h.send(c, h.state(c))
	}
}

// input is what a phone sends: where it aims, and whether it fires.
func (h *Hub) input(c *client, x *float64, fire *bool) {
	h.do(func() {
		if x != nil && !math.IsNaN(*x) {
			c.player.wanted = clamp(*x, halfCannonW, Width-halfCannonW)
		}
		if fire != nil {
			c.player.firing = *fire
		}
	})
}

// command is a button of the big screen.
func (h *Hub) command(name string, value int) {
	h.later(func(ctx context.Context) {
		var err error
		switch name {
		case "start":
			start := h.now() + countdownMs
			seconds := int64(clamp(float64(value), 10, maxRoundSecs))
			err = h.store.SetRound(ctx, Round{ID: strconv.FormatInt(start, 36), Start: start, End: start + seconds*1000})
		case "stop":
			err = h.store.SetRound(ctx, Round{})
		case "bots":
			err = h.store.SetBots(ctx, int(clamp(float64(value), 0, maxBots)))
		case "code":
			err = h.store.NewCode(ctx)
		}
		slog.Info("big screen command", "command", name, "value", value, "error", err)
	})
}

// --- Game loop -------------------------------------------------------------

func (h *Hub) receive(e Event) {
	switch e.Kind {
	case "pos":
		if e.From != h.info.Name {
			h.others[e.From] = e
		}
		return
	case "hit":
		if target := h.enemies[e.UID]; target != nil {
			target.hits = e.Hits
			if e.Hits%HitsToKill == 0 {
				// If the deletion is lost (server stopped), it can be shot again.
				target.dyingEnd = e.At + 8000
			}
		}
	case "kill":
		for len(h.deaths) > 0 && e.At-h.deaths[0] > 60000 {
			h.deaths = h.deaths[1:]
		}
		h.deaths = append(h.deaths, e.At)
	}
	h.broadcast("ev", e)
}

func (h *Hub) players() []*player {
	all := append([]*player(nil), h.bots...)
	for c := range h.clients {
		if c.player != nil {
			all = append(all, c.player)
		}
	}
	return all
}

func (h *Hub) step(now int64) {
	h.tick++
	running := h.shared.Round.Running(now)
	players := h.players()
	for _, p := range players {
		if p.bot {
			h.playBot(p, now, running)
		}
		limit := cannonSpeed * tickPeriod.Seconds()
		p.x += clamp(p.wanted-p.x, -limit, limit)
		cooldown := int64(shotCooldownMs)
		if p.bot {
			cooldown = botShotCooldownMs
		}
		if running && p.firing && now >= p.stunnedEnd && now-p.lastShot >= cooldown {
			p.lastShot = now
			h.shotID++
			s := shot{id: h.info.Name + "-" + strconv.Itoa(h.shotID), player: p.id, name: p.name, x: p.x, at: now}
			h.shots = append(h.shots, s)
			h.publish(Event{Kind: "shot", ID: s.id, Player: p.id, X: s.x, At: now})
		}
	}
	h.moveShots(now, running)
	h.moveBombs(now, running, players)

	if h.tick%3 == 0 {
		h.publish(Event{Kind: "pos", At: now, Cannons: cannons(players, now)})
	}
	if h.tick%2 == 0 && len(h.clients) > 0 {
		all := cannons(players, now)
		for name, event := range h.others {
			if now-event.At > 2000 {
				delete(h.others, name)
				continue
			}
			all = append(all, event.Cannons...)
		}
		h.broadcast("f", map[string]any{"t": now, "p": all})
	}
}

func cannons(players []*player, now int64) []cannon {
	out := make([]cannon, 0, len(players))
	for _, p := range players {
		out = append(out, cannon{ID: p.id, Name: p.name, X: math.Round(p.x), Stunned: now < p.stunnedEnd, Bot: p.bot})
	}
	return out
}

func (h *Hub) moveShots(now int64, running bool) {
	kept := h.shots[:0]
	for _, s := range h.shots {
		y := shotY(s.at, now)
		if y < -20 || !running {
			continue
		}
		if target := h.enemyAt(s.x, y, now); target != nil {
			h.hit(s, target, now)
			continue
		}
		kept = append(kept, s)
	}
	h.shots = kept
}

func (h *Hub) enemyAt(x, y float64, now int64) *enemy {
	for _, e := range h.enemies {
		if e.Ready && e.slot >= 0 && now >= e.dyingEnd && hitsEnemy(x, y, e.slot, now) {
			return e
		}
	}
	return nil
}

// hit is counted in Valkey, so the last of the three hits is unique even when
// it comes from two servers at once.
func (h *Hub) hit(s shot, target *enemy, now int64) {
	round := h.shared.Round.ID
	uid, pod, node, slot := target.UID, target.Name, target.Node, target.slot
	hitsTotal.Inc()
	h.later(func(ctx context.Context) {
		count, err := h.store.Hit(ctx, uid)
		if err != nil {
			slog.Warn("hit", "error", err)
			return
		}
		points := pointsHit
		if count%HitsToKill == 0 {
			points = pointsKill
			if err := h.store.QueueKill(ctx, kill{UID: uid, Pod: pod, Node: node, Slot: slot, Player: s.player, Round: round}); err != nil {
				slog.Warn("queue kill", "error", err)
			}
		}
		human := false
		done := make(chan struct{})
		h.do(func() {
			defer close(done)
			for c := range h.clients {
				if c.player != nil && c.player.id == s.player {
					c.player.score += points
					human = true
				}
			}
		})
		select {
		case <-done:
		case <-h.ending:
			return
		}
		if human { // bots stay out of the leaderboard
			if err := h.store.AddScore(ctx, round, s.player, points); err != nil {
				slog.Warn("score", "error", err)
			}
		}
		event := Event{Kind: "hit", From: h.info.Name, ID: s.id, Player: s.player, At: now, Slot: slot, UID: uid, Hits: count}
		if err := h.store.Publish(ctx, event); err != nil && ctx.Err() == nil {
			slog.Warn("publish", "error", err)
		}
	})
}

// moveBombs needs no message between servers: each one computes the same bombs
// and only checks its own players.
func (h *Hub) moveBombs(now int64, running bool, players []*player) {
	if !running {
		h.bombs = nil
		return
	}
	if period := now / bombPeriodMs; period != h.period {
		h.period = period
		at := period * bombPeriodMs
		for _, e := range h.enemies {
			if e.Ready && e.slot >= 0 && dropsBomb(h.shared.Round.ID, e.slot, period) {
				x, y := SlotPosition(e.slot, at)
				h.bombs = append(h.bombs, bomb{x: x, y: y + halfEnemyH, at: at})
				h.broadcast("ev", Event{Kind: "bomb", X: x, Y: y + halfEnemyH, At: at})
			}
		}
	}
	kept := h.bombs[:0]
	for _, b := range h.bombs {
		if b.y+bombSpeed*float64(now-b.at)/1000 < CannonY {
			kept = append(kept, b)
			continue
		}
		for _, p := range players {
			if math.Abs(p.x-b.x) <= halfCannonW && now >= p.stunnedEnd {
				p.stunnedEnd = now + stunMs
			}
		}
	}
	h.bombs = kept
}

// playBot aims at a random enemy for a while, where it will be when hit.
func (h *Hub) playBot(p *player, now int64, running bool) {
	if !running {
		p.firing = false
		return
	}
	if now >= p.until {
		p.until = now + 1000 + rand.Int64N(1500)
		p.victim = -1
		for _, e := range h.enemies { // map order is random enough
			if e.Ready && e.slot >= 0 {
				p.victim = e.slot
				break
			}
		}
	}
	p.firing = p.victim >= 0
	if p.victim >= 0 {
		_, y := SlotPosition(p.victim, now)
		flight := int64((CannonY - y) / shotSpeed * 1000)
		x, _ := SlotPosition(p.victim, now+flight)
		p.wanted = clamp(x, halfCannonW, Width-halfCannonW)
	}
}

func sortServers(servers []ServerInfo) {
	sort.Slice(servers, func(i, j int) bool { return servers[i].Name < servers[j].Name })
}
