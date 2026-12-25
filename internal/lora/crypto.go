package lora

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

const (
	// ProtoVersion identifies the LoRa wire protocol version authenticated in AAD.
	ProtoVersion uint8 = 1
	// MaxSessionCounter forces a fresh X25519 rekey well before any nonce limit.
	MaxSessionCounter uint64 = 1 << 30
	// DirectionC2M marks Court -> Main packets; DirectionM2C marks Main -> Court.
	DirectionC2M uint8 = 1
	DirectionM2C uint8 = 2
)

// FrameType classifies authenticated radio frames.
type FrameType uint8

const (
	FrameData         FrameType = 1
	FrameTransportACK FrameType = 2 // Transport received frame (NOT durable persistence yet)
	FrameDurableACK   FrameType = 3 // Verified event durably committed to SQLite
)

// HandshakeHello is sent by each side during ephemeral X25519 session setup,
// signed by that station's long-term Ed25519 identity key.
type HandshakeHello struct {
	TournamentID core.EntityID
	Sender       core.DeviceID
	Recipient    core.DeviceID
	SessionNonce [8]byte
	EphemeralPub [32]byte
	Signature    []byte
}

func (h HandshakeHello) signingBytes() []byte {
	buf := make([]byte, 0, 128)
	buf = append(buf, "shinpanda-lora-hs-v1\n"...)
	buf = append(buf, h.TournamentID...)
	buf = append(buf, 0)
	buf = append(buf, h.Sender...)
	buf = append(buf, 0)
	buf = append(buf, h.Recipient...)
	buf = append(buf, 0)
	buf = append(buf, h.SessionNonce[:]...)
	buf = append(buf, h.EphemeralPub[:]...)
	return buf
}

// NewHandshake generates a fresh ephemeral X25519 keypair and signs a HandshakeHello
// with the station's long-term Ed25519 identity key. Sessions are NEVER persisted.
func NewHandshake(tournamentID core.EntityID, self, peer core.DeviceID, edPriv ed25519.PrivateKey) (*ecdh.PrivateKey, HandshakeHello, error) {
	if !tournamentID.Valid() || self == "" || peer == "" || len(edPriv) != ed25519.PrivateKeySize {
		return nil, HandshakeHello{}, errors.New("invalid handshake parameters")
	}
	ephPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, HandshakeHello{}, err
	}
	var hello HandshakeHello
	hello.TournamentID = tournamentID
	hello.Sender = self
	hello.Recipient = peer
	if _, err := rand.Read(hello.SessionNonce[:]); err != nil {
		return nil, HandshakeHello{}, err
	}
	copy(hello.EphemeralPub[:], ephPriv.PublicKey().Bytes())
	hello.Signature = ed25519.Sign(edPriv, hello.signingBytes())
	return ephPriv, hello, nil
}

// ReplayWindow implements a 64-bit sliding replay bitmap. Callers MUST verify
// the AES-256-GCM authentication tag BEFORE calling Accept().
type ReplayWindow struct {
	initialized bool
	highest     uint64
	bitmap      uint64
}

// ReplayOutcome describes whether an authenticated sequence number is fresh,
// a duplicate (which should be re-ACKed without reapplying), or too old.
type ReplayOutcome int

const (
	ReplayAccept ReplayOutcome = iota
	ReplayDuplicate
	ReplayTooOld
)

// Accept updates the sliding replay window for an already-authenticated seq.
func (w *ReplayWindow) Accept(seq uint64) ReplayOutcome {
	if seq == 0 {
		return ReplayTooOld
	}
	if !w.initialized {
		w.initialized = true
		w.highest = seq
		w.bitmap = 1
		return ReplayAccept
	}
	if seq > w.highest {
		shift := seq - w.highest
		if shift >= 64 {
			w.bitmap = 1
		} else {
			w.bitmap = (w.bitmap << shift) | 1
		}
		w.highest = seq
		return ReplayAccept
	}
	diff := w.highest - seq
	if diff >= 64 {
		return ReplayTooOld
	}
	mask := uint64(1) << diff
	if w.bitmap&mask != 0 {
		return ReplayDuplicate
	}
	w.bitmap |= mask
	return ReplayAccept
}

// SealedFrame is the authenticated wire frame (header + AES-256-GCM ciphertext + 16-byte tag).
type SealedFrame struct {
	ProtoVersion uint8
	Type         FrameType
	Direction    uint8
	SessionID    [4]byte
	Seq          uint64
	MsgID        uint32
	FragIdx      uint8
	FragCount    uint8
	Ciphertext   []byte
}

// LinkSession holds ephemeral, non-persisted directional AES-256-GCM ciphers
// and a sliding replay window between one Court station and Main.
type LinkSession struct {
	mu           sync.Mutex
	tournamentID core.EntityID
	self         core.DeviceID
	peer         core.DeviceID
	sendDir      uint8
	recvDir      uint8
	sessionID    [4]byte
	sendAEAD     cipher.AEAD
	recvAEAD     cipher.AEAD
	sendSeq      uint64
	recvWindow   ReplayWindow
}

// EstablishSession verifies peerHello's Ed25519 signature, performs X25519 ECDH,
// and derives distinct directional AES-256-GCM keys via pure-stdlib HKDF-SHA256.
// isMain selects sendDir=DirectionM2C / recvDir=DirectionC2M (and vice versa).
func EstablishSession(
	tournamentID core.EntityID,
	self, peer core.DeviceID,
	isMain bool,
	localEphPriv *ecdh.PrivateKey,
	localHello, peerHello HandshakeHello,
	peerEdPub ed25519.PublicKey,
) (*LinkSession, error) {
	if peerHello.TournamentID != tournamentID || peerHello.Sender != peer || peerHello.Recipient != self {
		return nil, errors.New("handshake endpoint or tournament mismatch")
	}
	if len(peerEdPub) != ed25519.PublicKeySize || !ed25519.Verify(peerEdPub, peerHello.signingBytes(), peerHello.Signature) {
		return nil, errors.New("handshake Ed25519 signature verification failed")
	}
	peerEphPub, err := ecdh.X25519().NewPublicKey(peerHello.EphemeralPub[:])
	if err != nil {
		return nil, fmt.Errorf("invalid peer X25519 key: %w", err)
	}
	shared, err := localEphPriv.ECDH(peerEphPub)
	if err != nil {
		return nil, fmt.Errorf("X25519 ECDH failed: %w", err)
	}

	// Deterministic canonical transcript order (court first, main second) so both sides derive identical keys!
	courtHello, mainHello := localHello, peerHello
	if isMain {
		courtHello, mainHello = peerHello, localHello
	}
	saltH := sha256.New()
	saltH.Write([]byte("shinpanda-lora-salt-v1\n"))
	saltH.Write([]byte(tournamentID))
	saltH.Write([]byte{0})
	saltH.Write([]byte(courtHello.Sender))
	saltH.Write([]byte{0})
	saltH.Write([]byte(mainHello.Sender))
	saltH.Write(courtHello.SessionNonce[:])
	saltH.Write(mainHello.SessionNonce[:])
	saltH.Write(courtHello.EphemeralPub[:])
	saltH.Write(mainHello.EphemeralPub[:])
	salt := saltH.Sum(nil)

	prk := hkdfExtract(salt, shared)
	c2mKey := hkdfExpand(prk, []byte("shinpanda-lora-c2m-aes256gcm"), 32)
	m2cKey := hkdfExpand(prk, []byte("shinpanda-lora-m2c-aes256gcm"), 32)
	sidBytes := hkdfExpand(prk, []byte("shinpanda-lora-session-id"), 4)

	c2mAEAD, err := newAES256GCM(c2mKey)
	if err != nil {
		return nil, err
	}
	m2cAEAD, err := newAES256GCM(m2cKey)
	if err != nil {
		return nil, err
	}

	s := &LinkSession{
		tournamentID: tournamentID,
		self:         self,
		peer:         peer,
	}
	copy(s.sessionID[:], sidBytes)
	if isMain {
		s.sendDir, s.recvDir = DirectionM2C, DirectionC2M
		s.sendAEAD, s.recvAEAD = m2cAEAD, c2mAEAD
	} else {
		s.sendDir, s.recvDir = DirectionC2M, DirectionM2C
		s.sendAEAD, s.recvAEAD = c2mAEAD, m2cAEAD
	}
	return s, nil
}

// SessionID returns the 4-byte session identifier derived from the handshake.
func (s *LinkSession) SessionID() [4]byte { return s.sessionID }

// Seal encrypts and authenticates one frame with a strictly monotonic session
// nonce and full metadata AAD. Refuses to wrap past MaxSessionCounter (caller must rekey).
func (s *LinkSession) Seal(ft FrameType, msgID uint32, fragIdx, fragCount uint8, plaintext []byte) (SealedFrame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sendSeq >= MaxSessionCounter {
		return SealedFrame{}, errors.New("LoRa session counter exhausted — fresh X25519 rekey required")
	}
	s.sendSeq++
	seq := s.sendSeq
	f := SealedFrame{
		ProtoVersion: ProtoVersion,
		Type:         ft,
		Direction:    s.sendDir,
		SessionID:    s.sessionID,
		Seq:          seq,
		MsgID:        msgID,
		FragIdx:      fragIdx,
		FragCount:    fragCount,
	}
	nonce := makeNonce(s.sessionID, s.sendDir, seq)
	aad := makeFrameAAD(s.tournamentID, s.self, s.peer, f)
	f.Ciphertext = s.sendAEAD.Seal(nil, nonce[:], plaintext, aad)
	return f, nil
}

// Open authenticates a received frame FIRST (before touching replay state!),
// verifies sessionID/direction/AAD, then checks the 64-bit sliding replay bitmap.
func (s *LinkSession) Open(f SealedFrame) ([]byte, ReplayOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.ProtoVersion != ProtoVersion {
		return nil, ReplayTooOld, errors.New("unsupported LoRa protocol version")
	}
	if f.SessionID != s.sessionID || f.Direction != s.recvDir {
		return nil, ReplayTooOld, errors.New("frame session ID or direction mismatch")
	}
	nonce := makeNonce(f.SessionID, f.Direction, f.Seq)
	aad := makeFrameAAD(s.tournamentID, s.peer, s.self, f)
	// Authenticate BEFORE advancing replay state!
	plain, err := s.recvAEAD.Open(nil, nonce[:], f.Ciphertext, aad)
	if err != nil {
		return nil, ReplayTooOld, errors.New("LoRa AEAD authentication failed")
	}
	outcome := s.recvWindow.Accept(f.Seq)
	if outcome != ReplayAccept {
		// Never expose replayed/stale plaintext to callers; callers may still
		// send a duplicate transport ACK when outcome == ReplayDuplicate.
		return nil, outcome, nil
	}
	return plain, outcome, nil
}

func makeNonce(sessionID [4]byte, dir uint8, seq uint64) [12]byte {
	var nonce [12]byte
	copy(nonce[0:4], sessionID[:])
	nonce[4] = dir
	// 56-bit big-endian counter (max 2^56-1, capped at 2^30 before forced rekey).
	nonce[5] = byte(seq >> 48)
	nonce[6] = byte(seq >> 40)
	nonce[7] = byte(seq >> 32)
	nonce[8] = byte(seq >> 24)
	nonce[9] = byte(seq >> 16)
	nonce[10] = byte(seq >> 8)
	nonce[11] = byte(seq)
	return nonce
}

func makeFrameAAD(tournamentID core.EntityID, sender, recipient core.DeviceID, f SealedFrame) []byte {
	var buf []byte
	buf = append(buf, "shinpanda-lora-aad-v1\n"...)
	buf = append(buf, f.ProtoVersion, byte(f.Type), f.Direction, f.FragIdx, f.FragCount)
	buf = append(buf, f.SessionID[:]...)
	var num [12]byte
	binary.BigEndian.PutUint64(num[0:8], f.Seq)
	binary.BigEndian.PutUint32(num[8:12], f.MsgID)
	buf = append(buf, num[:]...)
	buf = append(buf, tournamentID...)
	buf = append(buf, 0)
	buf = append(buf, sender...)
	buf = append(buf, 0)
	buf = append(buf, recipient...)
	return buf
}

func newAES256GCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Pure-stdlib RFC 5869 HKDF-SHA256 (Extract + Expand).
func hkdfExtract(salt, ikm []byte) []byte {
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func hkdfExpand(prk, info []byte, length int) []byte {
	out := make([]byte, 0, length)
	var prev []byte
	for ctr := byte(1); len(out) < length; ctr++ {
		mac := hmac.New(sha256.New, prk)
		mac.Write(prev)
		mac.Write(info)
		mac.Write([]byte{ctr})
		prev = mac.Sum(nil)
		out = append(out, prev...)
	}
	return out[:length]
}
