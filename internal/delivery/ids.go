package delivery

import (
	"crypto/sha256"
	"encoding/hex"
)

func StableID(eventID, destinationID string) string {
	sum := sha256.Sum256([]byte(eventID + "\x00" + destinationID))
	return "dlv_" + hex.EncodeToString(sum[:12])
}
