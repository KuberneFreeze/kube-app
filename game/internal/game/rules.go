package game

import (
	"hash/fnv"
	"math"
	"strconv"
)

// The world is a 1000 x 800 field. Every server and every browser computes the
// position of the enemies from the clock alone (see Formation and its twin in
// web/assets/game.js), so nothing has to be synchronised.
const (
	Width   = 1000.0
	CannonY = 740.0

	MaxSlots = 16 // 4 x 4 grid: room for the 12 pods and the ones being replaced
	columns  = 4

	HitsToKill = 3

	shotSpeed   = 900.0  // units per second
	bombSpeed   = 330.0  // units per second
	cannonSpeed = 1600.0 // units per second
	halfEnemyW  = 55.0
	halfEnemyH  = 40.0
	halfCannonW = 32.0

	shotCooldownMs    = 250
	botShotCooldownMs = 900
	stunMs            = 1200
	bombPeriodMs      = 400
	bombOdds          = 14 // one enemy out of 14 drops a bomb at each period

	pointsHit  = 10
	pointsKill = 100
)

// Formation returns the offset of the whole enemy grid at time t (Unix ms).
func Formation(t int64) (dx, dy float64) {
	phase := float64(t%9000) / 9000
	triangle := 4*math.Abs(phase-0.5) - 1 // 1, -1, 1
	return 110 * triangle, 18 * math.Sin(2*math.Pi*float64(t%4000)/4000)
}

// SlotPosition returns the centre of the enemy of a slot at time t.
func SlotPosition(slot int, t int64) (x, y float64) {
	dx, dy := Formation(t)
	return 200 + 200*float64(slot%columns) + dx, 110 + 120*float64(slot/columns) + dy
}

func shotY(firedAt, t int64) float64 {
	return CannonY - 30 - shotSpeed*float64(t-firedAt)/1000
}

func hitsEnemy(x, y float64, slot int, t int64) bool {
	ex, ey := SlotPosition(slot, t)
	return math.Abs(x-ex) <= halfEnemyW && math.Abs(y-ey) <= halfEnemyH
}

// dropsBomb decides, the same way on every server, whether the enemy of a slot
// drops a bomb during a period.
func dropsBomb(round string, slot int, period int64) bool {
	h := fnv.New32a()
	_, _ = h.Write([]byte(round + "/" + strconv.Itoa(slot) + "/" + strconv.FormatInt(period, 10)))
	return h.Sum32()%bombOdds == 0
}

func clamp(v, low, high float64) float64 { return math.Max(low, math.Min(high, v)) }
