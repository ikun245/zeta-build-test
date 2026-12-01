package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
)

func main() {
	seed, err := base64.StdEncoding.DecodeString(os.Getenv("CONFIG_SIGNING_SEED"))
	if err != nil || len(seed) != ed25519.SeedSize {
		fmt.Fprintln(os.Stderr, "CONFIG_SIGNING_SEED must be a base64-encoded 32-byte seed")
		os.Exit(1)
	}
	key := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	fmt.Println(base64.StdEncoding.EncodeToString(key))
}
