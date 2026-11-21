package core

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"testing"
)

func signingTestKey(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

func TestSignVerifyRoundTrip(t *testing.T) {
	key := signingTestKey(1)
	e := Sign(signingTestEvent(), key)
	if err := Verify(e, key.Public().(ed25519.PublicKey)); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRejectsTampering(t *testing.T) {
	key := signingTestKey(1)
	pub := key.Public().(ed25519.PublicKey)
	tests := []struct {
		name   string
		change func(*Event)
		key    ed25519.PublicKey
	}{
		{"payload changed", func(e *Event) { e.Payload = []byte("null") }, pub},
		{"wrong key", func(*Event) {}, signingTestKey(2).Public().(ed25519.PublicKey)},
		{"invalid public key length", func(*Event) {}, pub[:1]},
		{"invalid payload", func(e *Event) { e.Payload = []byte("{") }, pub},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := Sign(signingTestEvent(), key)
			tt.change(&e)
			if err := Verify(e, tt.key); !errors.Is(err, ErrBadSignature) {
				t.Fatalf("Verify() = %v, want ErrBadSignature", err)
			}
		})
	}
}

func TestSignRejectsInvalidInput(t *testing.T) {
	key := signingTestKey(1)
	pub := key.Public().(ed25519.PublicKey)
	e := Sign(signingTestEvent(), key)
	badPayload := e
	badPayload.Payload = []byte("{")
	for _, signed := range []Event{Sign(e, key[:1]), Sign(badPayload, key)} {
		if len(signed.Sig) != 0 || !errors.Is(Verify(signed, pub), ErrBadSignature) {
			t.Fatal("invalid input must produce an unverifiable event without a signature")
		}
	}
}
