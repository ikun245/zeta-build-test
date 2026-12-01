package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Payload is the exact JSON object signed by the server.
type Payload struct {
	AppID     string    `json:"appId"`
	Version   uint64    `json:"version"`
	ExpiresAt time.Time `json:"expiresAt"`
	Domains   []string  `json:"domains"`
}

// Envelope signs the decoded payload bytes, not the surrounding JSON.
type Envelope struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}

func Validate(p Payload, now time.Time) error {
	if strings.TrimSpace(p.AppID) == "" || p.Version == 0 {
		return errors.New("app ID and nonzero version are required")
	}
	if !p.ExpiresAt.After(now) {
		return errors.New("configuration has expired")
	}
	if len(p.Domains) == 0 {
		return errors.New("at least one domain is required")
	}
	seen := make(map[string]bool, len(p.Domains))
	for _, domain := range p.Domains {
		u, err := url.Parse(domain)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
			(u.Path != "" && u.Path != "/") {
			return fmt.Errorf("invalid HTTPS origin %q", domain)
		}
		if seen[domain] {
			return fmt.Errorf("duplicate origin %q", domain)
		}
		seen[domain] = true
	}
	return nil
}

func Sign(p Payload, key ed25519.PrivateKey, now time.Time) (Envelope, error) {
	if len(key) != ed25519.PrivateKeySize {
		return Envelope{}, errors.New("invalid Ed25519 private key")
	}
	if err := Validate(p, now); err != nil {
		return Envelope{}, err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return Envelope{}, fmt.Errorf("encode configuration: %w", err)
	}
	return Envelope{
		Payload:   base64.StdEncoding.EncodeToString(data),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, data)),
	}, nil
}

func Verify(e Envelope, key ed25519.PublicKey, appID string, minVersion uint64, now time.Time) (Payload, error) {
	var p Payload
	if len(key) != ed25519.PublicKeySize {
		return p, errors.New("invalid Ed25519 public key")
	}
	data, err := base64.StdEncoding.DecodeString(e.Payload)
	if err != nil {
		return p, fmt.Errorf("decode payload: %w", err)
	}
	signature, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil {
		return p, fmt.Errorf("decode signature: %w", err)
	}
	if !ed25519.Verify(key, data, signature) {
		return p, errors.New("invalid signature")
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return Payload{}, fmt.Errorf("decode configuration: %w", err)
	}
	if err := Validate(p, now); err != nil {
		return Payload{}, err
	}
	if p.AppID != appID {
		return Payload{}, errors.New("configuration belongs to another app")
	}
	if p.Version < minVersion {
		return Payload{}, errors.New("configuration rollback rejected")
	}
	return p, nil
}
