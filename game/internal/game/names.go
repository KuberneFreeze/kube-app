package game

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/fnv"
)

// Names are generated, never typed: nothing offensive can reach the big screen.
var (
	animals = []string{
		"Renard", "Pingouin", "Morse", "Narval", "Ours", "Loup", "Lynx", "Hibou", "Castor", "Phoque",
		"Bison", "Corbeau", "Mammouth", "Yéti", "Husky", "Élan", "Dauphin", "Poulpe", "Gecko", "Panda",
	}
	adjectives = []string{
		"givré", "glacé", "polaire", "boréal", "cosmique", "turbo", "masqué", "royal", "furtif", "électrique",
		"lunaire", "pixelisé", "invincible", "affamé", "sonique", "distrait", "explosif", "mystique", "agile", "gelé",
	}
)

// PlayerID derives the public identifier of a player from the private token
// kept by the browser.
func PlayerID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:6])
}

func PlayerName(id string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	n := h.Sum32()
	return fmt.Sprintf("%s %s %d", animals[n%20], adjectives[n/20%20], n/400%100)
}

// randomCode returns a code without ambiguous letters, typed by hand when a
// phone cannot scan the QR code.
func randomCode(length int) string {
	const alphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // 31 symbols
	out := make([]byte, 0, length)
	buffer := make([]byte, 1)
	for len(out) < length {
		_, _ = rand.Read(buffer)
		if buffer[0] < 248 { // 8 x 31: no bias
			out = append(out, alphabet[buffer[0]%31])
		}
	}
	return string(out)
}
