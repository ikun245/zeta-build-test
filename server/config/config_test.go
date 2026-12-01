package config

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"
)

func TestSignAndVerify(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	payload := Payload{AppID: "app-one", Version: 2, ExpiresAt: now.Add(time.Hour), Domains: []string{"https://example.com"}}
	env, err := Sign(payload, priv, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(env, pub, "app-one", 2, now)
	if err != nil || got.AppID != payload.AppID || got.Version != payload.Version {
		t.Fatalf("valid configuration: got %+v, error %v", got, err)
	}

	t.Run("tampered", func(t *testing.T) {
		bad := env
		bad.Payload = base64.StdEncoding.EncodeToString([]byte(`{"appId":"other"}`))
		if _, err := Verify(bad, pub, "app-one", 0, now); err == nil {
			t.Fatal("tampered payload accepted")
		}
	})
	t.Run("wrong app", func(t *testing.T) {
		if _, err := Verify(env, pub, "app-two", 0, now); err == nil {
			t.Fatal("wrong app accepted")
		}
	})
	t.Run("rollback", func(t *testing.T) {
		if _, err := Verify(env, pub, "app-one", 3, now); err == nil {
			t.Fatal("rollback accepted")
		}
	})
	t.Run("expired", func(t *testing.T) {
		if _, err := Verify(env, pub, "app-one", 0, payload.ExpiresAt); err == nil {
			t.Fatal("expired configuration accepted")
		}
	})
}

func TestSignRejectsInvalidOrigins(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, origin := range []string{"http://example.com", "https://user@example.com", "https://example.com/path", "https://example.com?next=x", "https://example.com#fragment"} {
		t.Run(origin, func(t *testing.T) {
			_, err := Sign(Payload{AppID: "app", Version: 1, ExpiresAt: now.Add(time.Hour), Domains: []string{origin}}, key, now)
			if err == nil {
				t.Fatal("invalid origin accepted")
			}
		})
	}
}
