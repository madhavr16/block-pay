package id

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func New() string {
	var entropy [8]byte
	_, _ = rand.Read(entropy[:])
	return time.Now().UTC().Format("20060102150405") + "-" + hex.EncodeToString(entropy[:])
}
