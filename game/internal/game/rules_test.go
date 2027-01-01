package game

import (
	"math"
	"regexp"
	"testing"
)

func TestEnemiesStayInTheField(t *testing.T) {
	for at := int64(0); at < 36000; at += 50 {
		for slot := range MaxSlots {
			x, y := SlotPosition(slot, at)
			if x-halfEnemyW < 0 || x+halfEnemyW > Width || y-halfEnemyH < 0 || y+halfEnemyH > CannonY-100 {
				t.Fatalf("slot %d at %d is out of the field: %.0f, %.0f", slot, at, x, y)
			}
		}
	}
}

// A shot must never jump over an enemy between two steps of the game loop.
func TestShotCannotSkipAnEnemy(t *testing.T) {
	if step := shotSpeed * tickPeriod.Seconds(); step >= 2*halfEnemyH {
		t.Fatalf("a shot moves by %.0f per step, an enemy is %.0f high", step, 2*halfEnemyH)
	}
}

func TestBombsAreRareAndRepeatable(t *testing.T) {
	dropped := 0
	for period := range int64(14000) {
		first := dropsBomb("round", 3, period)
		if first != dropsBomb("round", 3, period) {
			t.Fatal("two servers would see different bombs")
		}
		if first {
			dropped++
		}
	}
	if math.Abs(float64(dropped)-1000) > 200 {
		t.Fatalf("%d bombs, want about 1000", dropped)
	}
}

func TestNamesAndCodes(t *testing.T) {
	id := PlayerID("a token")
	if id != PlayerID("a token") || id == PlayerID("another token") {
		t.Fatal("a player must be recognised by the token only")
	}
	if PlayerName(id) != PlayerName(id) || PlayerName(id) == "" {
		t.Fatal("unstable name")
	}
	if code := randomCode(5); !regexp.MustCompile(`^[A-HJKMNP-Z2-9]{5}$`).MatchString(code) {
		t.Fatalf("unexpected code %q", code)
	}
}
