package core

import (
	"crypto/ed25519"
	"errors"
)

// ErrBadSignature indicates that the event signature could not be verified.
var ErrBadSignature = errors.New("bad event signature")

// KeyRing maps enrolled devices to their public keys.
type KeyRing map[DeviceID]ed25519.PublicKey

// Sign returns a copy of the event with its signature set. If either input
// is invalid, the returned event has no signature.
func Sign(e Event, key ed25519.PrivateKey) Event {
	e.Sig = nil
	if len(key) == ed25519.PrivateKeySize {
		if message := e.SigningBytes(); message != nil {
			e.Sig = ed25519.Sign(key, message)
		}
	}
	return e
}

// Verify checks the event signature against the given public key.
func Verify(e Event, pub ed25519.PublicKey) error {
	message := e.SigningBytes()
	if message == nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, message, e.Sig) {
		return ErrBadSignature
	}
	return nil
}
