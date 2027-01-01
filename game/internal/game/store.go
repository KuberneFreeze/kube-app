package game

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Keys shared by the game servers. Valkey holds only short-lived game data: if
// it restarts, the scores are lost and the game goes on.
const (
	keySlots     = "invaders:slots"     // hash: pod UID -> slot
	keyHits      = "invaders:hits"      // hash: pod UID -> hits received
	keyKills     = "invaders:kills"     // list: pods to delete
	keyKillToken = "invaders:killtoken" // at most one deletion per killInterval
	keyKillCount = "invaders:killcount"
	keyRound     = "invaders:round"
	keyCode      = "invaders:code"
	keyBots      = "invaders:bots"
	keyServers   = "invaders:servers" // hash: server name -> ServerInfo
	keyScore     = "invaders:score:"  // sorted set per round: player -> points
	channel      = "invaders:events"

	// killInterval caps the whole game at 2 deletions per second, whatever the
	// number of players: the control plane also runs everything else.
	killInterval  = 500 * time.Millisecond
	serverTimeout = 5 * time.Second
)

// Round is a game of a few minutes. Shots only count while it runs, so no pod
// is ever deleted outside a round started from the big screen.
type Round struct {
	ID    string `json:"id"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}

func (r Round) Running(now int64) bool { return r.ID != "" && now >= r.Start && now < r.End }

type ServerInfo struct {
	Name    string `json:"n"`
	Node    string `json:"o"`
	Players int    `json:"p"`
	SeenAt  int64  `json:"t"`
}

type ScoreLine struct {
	ID    string `json:"id"`
	Name  string `json:"n"`
	Score int    `json:"s"`
}

// Shared is what a server reads from Valkey twice a second.
type Shared struct {
	Round   Round
	Board   []ScoreLine
	Servers []ServerInfo
	Hits    map[string]int
	Kills   int
	Bots    int
	Code    string
}

type kill struct {
	UID    string `json:"u"`
	Pod    string `json:"pod"`
	Node   string `json:"o"`
	Slot   int    `json:"s"`
	Player string `json:"p"`
	Round  string `json:"r"`
}

type Store struct{ db *redis.Client }

func NewStore(ctx context.Context, addr string) (*Store, error) {
	db := redis.NewClient(&redis.Options{Addr: addr})
	store := &Store{db: db}
	// Valkey may start after the game server.
	var err error
	for range 30 {
		if err = db.Ping(ctx).Err(); err == nil {
			return store, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return nil, fmt.Errorf("valkey %s: %w", addr, err)
}

func (s *Store) Close() { _ = s.db.Close() }

// claimSlots gives each pod the lowest free slot, once, whichever server asks.
var claimSlots = redis.NewScript(`
local used = {}
for _, slot in ipairs(redis.call('HVALS', KEYS[1])) do used[tonumber(slot)] = true end
local out = {}
for i = 2, #ARGV do
  local slot = redis.call('HGET', KEYS[1], ARGV[i])
  if not slot then
    slot = -1
    for n = 0, tonumber(ARGV[1]) - 1 do
      if not used[n] then
        slot = n
        used[n] = true
        redis.call('HSET', KEYS[1], ARGV[i], n)
        break
      end
    end
  end
  out[#out + 1] = tonumber(slot)
end
return out`)

// Slots frees the places of the pods gone and returns those of the pods alive
// (-1: no place left).
func (s *Store) Slots(ctx context.Context, alive, gone []string) (map[string]int, error) {
	if len(gone) > 0 {
		if err := errors.Join(s.db.HDel(ctx, keySlots, gone...).Err(), s.db.HDel(ctx, keyHits, gone...).Err()); err != nil {
			return nil, err
		}
	}
	slots := make(map[string]int, len(alive))
	if len(alive) == 0 {
		return slots, nil
	}
	args := []any{MaxSlots}
	for _, uid := range alive {
		args = append(args, uid)
	}
	values, err := claimSlots.Run(ctx, s.db, []string{keySlots}, args...).Int64Slice()
	if err != nil {
		return nil, err
	}
	for i, uid := range alive {
		slots[uid] = int(values[i])
	}
	return slots, nil
}

// KnownPods lists the pods that hold a slot, to find the ones deleted while no
// server was running.
func (s *Store) KnownPods(ctx context.Context) ([]string, error) {
	return s.db.HKeys(ctx, keySlots).Result()
}

// Hit counts one hit and returns the total for this pod.
func (s *Store) Hit(ctx context.Context, uid string) (int, error) {
	n, err := s.db.HIncrBy(ctx, keyHits, uid, 1).Result()
	return int(n), err
}

func (s *Store) AddScore(ctx context.Context, round, player string, points int) error {
	key := keyScore + round
	if err := s.db.ZIncrBy(ctx, key, float64(points), player).Err(); err != nil {
		return err
	}
	return s.db.Expire(ctx, key, 6*time.Hour).Err()
}

func (s *Store) Score(ctx context.Context, round, player string) int {
	score, _ := s.db.ZScore(ctx, keyScore+round, player).Result()
	return int(score)
}

func (s *Store) QueueKill(ctx context.Context, k kill) error {
	data, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return s.db.RPush(ctx, keyKills, data).Err()
}

// NextKill returns the next pod to delete, or nil when there is none or when
// another deletion just took place.
func (s *Store) NextKill(ctx context.Context) (*kill, error) {
	if n, err := s.db.LLen(ctx, keyKills).Result(); err != nil || n == 0 {
		return nil, err
	}
	if ok, err := s.db.SetNX(ctx, keyKillToken, 1, killInterval).Result(); err != nil || !ok {
		return nil, err
	}
	data, err := s.db.LPop(ctx, keyKills).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	k := &kill{}
	return k, json.Unmarshal(data, k)
}

func (s *Store) CountKill(ctx context.Context) error { return s.db.Incr(ctx, keyKillCount).Err() }

func (s *Store) SetRound(ctx context.Context, round Round) error {
	data, err := json.Marshal(round)
	if err != nil {
		return err
	}
	if err := s.db.Del(ctx, keyKills, keyHits).Err(); err != nil {
		return err
	}
	return s.db.Set(ctx, keyRound, data, 0).Err()
}

func (s *Store) SetBots(ctx context.Context, n int) error { return s.db.Set(ctx, keyBots, n, 0).Err() }

// Code returns the code of the QR code, created once by the first server.
func (s *Store) Code(ctx context.Context) (string, error) {
	if err := s.db.SetNX(ctx, keyCode, randomCode(5), 0).Err(); err != nil {
		return "", err
	}
	return s.db.Get(ctx, keyCode).Result()
}

func (s *Store) NewCode(ctx context.Context) error {
	return s.db.Set(ctx, keyCode, randomCode(5), 0).Err()
}

func (s *Store) Announce(ctx context.Context, info ServerInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return s.db.HSet(ctx, keyServers, info.Name, data).Err()
}

func (s *Store) Leave(ctx context.Context, name string) error {
	return s.db.HDel(ctx, keyServers, name).Err()
}

func (s *Store) Read(ctx context.Context, now int64) (Shared, error) {
	shared := Shared{Hits: map[string]int{}}
	code, err := s.Code(ctx)
	if err != nil {
		return shared, err
	}
	shared.Code = code

	pipe := s.db.Pipeline()
	round := pipe.Get(ctx, keyRound)
	servers := pipe.HGetAll(ctx, keyServers)
	hits := pipe.HGetAll(ctx, keyHits)
	kills := pipe.Get(ctx, keyKillCount)
	bots := pipe.Get(ctx, keyBots)
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return shared, err
	}
	if data, err := round.Bytes(); err == nil {
		if err := json.Unmarshal(data, &shared.Round); err != nil {
			return shared, err
		}
	}
	shared.Kills, _ = kills.Int()
	shared.Bots, _ = bots.Int()
	for uid, n := range hits.Val() {
		var count int
		if _, err := fmt.Sscan(n, &count); err == nil {
			shared.Hits[uid] = count
		}
	}
	for name, data := range servers.Val() {
		info := ServerInfo{}
		if json.Unmarshal([]byte(data), &info) != nil || now-info.SeenAt > serverTimeout.Milliseconds() {
			_ = s.Leave(ctx, name) // crashed without a goodbye
			continue
		}
		shared.Servers = append(shared.Servers, info)
	}
	sortServers(shared.Servers)

	if shared.Round.ID != "" {
		lines, err := s.db.ZRevRangeWithScores(ctx, keyScore+shared.Round.ID, 0, 9).Result()
		if err != nil {
			return shared, err
		}
		for _, line := range lines {
			id := fmt.Sprint(line.Member)
			shared.Board = append(shared.Board, ScoreLine{ID: id, Name: PlayerName(id), Score: int(line.Score)})
		}
	}
	return shared, nil
}

func (s *Store) Publish(ctx context.Context, event Event) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return s.db.Publish(ctx, channel, data).Err()
}

// Subscribe calls handle for each event of every server, until ctx ends. The
// client reconnects by itself when Valkey restarts.
func (s *Store) Subscribe(ctx context.Context, handle func(Event)) {
	subscription := s.db.Subscribe(ctx, channel)
	defer func() { _ = subscription.Close() }()
	messages := subscription.Channel(redis.WithChannelSize(1000))
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-messages:
			if !ok {
				return
			}
			event := Event{}
			if json.NewDecoder(strings.NewReader(message.Payload)).Decode(&event) == nil {
				handle(event)
			}
		}
	}
}
