package sync

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// EnrollVersion identifies the one-time invite .shinpanda-enroll format.
const EnrollVersion = 2

// EnrollBundle is a Main-signed one-time enrollment bundle written to USB.
// It NEVER contains a reusable station private key: it carries a one-time
// invite claim seed authorized by DeviceInviteIssued. The joining laptop
// generates its own fresh local Ed25519 keypair and emits DeviceInviteClaimed.
// For display stations, PackBytes is intentionally omitted (display confidentiality).
type EnrollBundle struct {
	Version              int              `json:"version"`
	ReducerVersion       int              `json:"reducer_version"`
	TournamentID         core.EntityID    `json:"tournament_id"`
	TournamentName       string           `json:"tournament_name"`
	BootstrapMain        core.DeviceID    `json:"bootstrap_main"`
	BootstrapPub         []byte           `json:"bootstrap_pub"`
	BootstrapFingerprint string           `json:"bootstrap_fingerprint"`
	InviteID             core.EntityID    `json:"invite_id"`
	InviteName           string           `json:"invite_name"`
	Role                 core.StationRole `json:"role"`
	AssignCourtID        core.EntityID    `json:"assign_court_id,omitempty"`
	InviteSeed           []byte           `json:"invite_seed"`
	PackBytes            []byte           `json:"pack_bytes,omitempty"`
	PackSHA256           string           `json:"pack_sha256,omitempty"`
	CreatedAt            int64            `json:"created_at"`
	SignerDevice         core.DeviceID    `json:"signer_device"`
	SignerPub            []byte           `json:"signer_pub"`
	Signature            []byte           `json:"signature"`
}

// EnrollPreview is shown on the joining laptop BEFORE committing so the
// volunteer can visually compare BootstrapFingerprint with Head Table.
type EnrollPreview struct {
	TournamentID         core.EntityID    `json:"tournament_id"`
	TournamentName       string           `json:"tournament_name"`
	BootstrapMain        core.DeviceID    `json:"bootstrap_main"`
	BootstrapFingerprint string           `json:"bootstrap_fingerprint"`
	InviteID             core.EntityID    `json:"invite_id"`
	InviteName           string           `json:"invite_name"`
	Role                 core.StationRole `json:"role"`
	AssignCourtID        core.EntityID    `json:"assign_court_id,omitempty"`
	CreatedAt            int64            `json:"created_at"`
}

// EnrollClaimResult holds the locally generated station identity and DB setup
// created when a joining laptop accepts a .shinpanda-enroll bundle.
type EnrollClaimResult struct {
	Preview       EnrollPreview
	StationDevice core.DeviceID
	StationSeed   []byte
	ClaimEvent    core.Event
}

func (b EnrollBundle) signingBytes() ([]byte, error) {
	unsigned := b
	unsigned.Signature = nil
	unsigned.PackBytes = nil // Covered via PackSHA256 so signing is compact and exact.
	body, err := json.Marshal(unsigned)
	if err != nil {
		return nil, err
	}
	return append([]byte("shinpanda-enroll-v2\n"), body...), nil
}

// CreateEnrollBundle issues a one-time DeviceInviteIssued event on Main and
// packages a signed .shinpanda-enroll bundle ready for a single-trip USB join.
func CreateEnrollBundle(
	st *store.Store,
	mainDevice core.DeviceID,
	mainPriv ed25519.PrivateKey,
	inviteID core.EntityID,
	stationName string,
	role core.StationRole,
	assignCourtID core.EntityID,
	operator string,
	requestID string,
) ([]byte, EnrollPreview, error) {
	stationName = strings.TrimSpace(stationName)
	if st == nil || mainDevice == "" || len(mainPriv) != ed25519.PrivateKeySize || !inviteID.Valid() || stationName == "" || !role.Valid() || role == core.RoleMain {
		return nil, EnrollPreview{}, errors.New("invalid enrollment bundle parameters")
	}
	bootstrap, keys, err := st.PublicTrust()
	if err != nil {
		return nil, EnrollPreview{}, err
	}
	bootstrapPub := keys[bootstrap]
	if bootstrap == "" || len(bootstrapPub) != ed25519.PublicKeySize {
		return nil, EnrollPreview{}, errors.New("bootstrap trust is not initialized")
	}
	log, _, err := st.RestoreLog(nil)
	if err != nil {
		return nil, EnrollPreview{}, err
	}
	state := core.FoldTournament(log, bootstrap)
	if !state.Tournament.ID.Valid() {
		return nil, EnrollPreview{}, errors.New("tournament must exist before creating an enrollment bundle")
	}
	if state.Authority.Main != mainDevice {
		return nil, EnrollPreview{}, errors.New("only the active Main table can create station enrollment bundles")
	}

	inviteSeed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(inviteSeed); err != nil {
		return nil, EnrollPreview{}, fmt.Errorf("generate invite key: %w", err)
	}
	invitePriv := ed25519.NewKeyFromSeed(inviteSeed)
	invitePub := invitePriv.Public().(ed25519.PublicKey)

	invitePayload := core.DeviceInvite{
		InviteID:      inviteID,
		InviteKey:     invitePub,
		Name:          stationName,
		Role:          role,
		AssignCourtID: assignCourtID,
	}
	if assignCourtID != "" {
		c, ok := state.Courts[assignCourtID]
		if !ok {
			return nil, EnrollPreview{}, errors.New("unknown court for enrollment assignment")
		}
		invitePayload.CourtPrevDevice = c.DeviceID
		invitePayload.ExpectedAssignment = c.AssignmentEvent
		if c.DeviceID != "" {
			// Use contiguous accepted VersionVector prefix (not raw SQL MAX(seq))!
			invitePayload.CourtThroughSeq = log.VersionVector()[c.DeviceID]
		}
	}

	if _, err := st.Write(mainDevice, mainPriv, requestID, store.EventDraft{
		Type:     core.DeviceInviteIssued,
		Payload:  invitePayload,
		Operator: operator,
	}, time.Now().UnixMilli()); err != nil {
		return nil, EnrollPreview{}, fmt.Errorf("record invite issuance: %w", err)
	}

	var packBytes []byte
	var packSHA string
	// Display confidentiality: NEVER embed the private tournament pack in a display bundle!
	if role != core.RoleDisplay {
		packBytes, _, err = ExportPack(st, mainDevice, mainPriv, "Head Table")
		if err != nil {
			return nil, EnrollPreview{}, fmt.Errorf("export initial pack for enrollment: %w", err)
		}
		sum := sha256.Sum256(packBytes)
		packSHA = hex.EncodeToString(sum[:])
	}

	fp := core.KeyFingerprint(bootstrapPub)
	signerPub := mainPriv.Public().(ed25519.PublicKey)
	bundle := EnrollBundle{
		Version:              EnrollVersion,
		ReducerVersion:       core.ReducerVersion,
		TournamentID:         state.Tournament.ID,
		TournamentName:       state.Tournament.Name,
		BootstrapMain:        bootstrap,
		BootstrapPub:         append([]byte(nil), bootstrapPub...),
		BootstrapFingerprint: fp,
		InviteID:             inviteID,
		InviteName:           stationName,
		Role:                 role,
		AssignCourtID:        assignCourtID,
		InviteSeed:           inviteSeed,
		PackBytes:            packBytes,
		PackSHA256:           packSHA,
		CreatedAt:            time.Now().UnixMilli(),
		SignerDevice:         mainDevice,
		SignerPub:            append([]byte(nil), signerPub...),
	}
	msg, err := bundle.signingBytes()
	if err != nil {
		return nil, EnrollPreview{}, err
	}
	bundle.Signature = ed25519.Sign(mainPriv, msg)
	raw, err := json.Marshal(bundle)
	if err != nil {
		return nil, EnrollPreview{}, err
	}
	preview := EnrollPreview{
		TournamentID:         bundle.TournamentID,
		TournamentName:       bundle.TournamentName,
		BootstrapMain:        bundle.BootstrapMain,
		BootstrapFingerprint: fp,
		InviteID:             bundle.InviteID,
		InviteName:           bundle.InviteName,
		Role:                 bundle.Role,
		AssignCourtID:        bundle.AssignCourtID,
		CreatedAt:            bundle.CreatedAt,
	}
	return raw, preview, nil
}

// InspectEnrollBundle validates an enrollment bundle's format, digest, reducer
// version, and signature so the joining UI can display BootstrapFingerprint
// for head-table verification before provisioning local storage.
func InspectEnrollBundle(raw []byte) (EnrollBundle, EnrollPreview, error) {
	if len(raw) == 0 || len(raw) > MaxPackFileBytes+65536 {
		return EnrollBundle{}, EnrollPreview{}, errors.New("enrollment file is empty or exceeds maximum size")
	}
	var b EnrollBundle
	if err := strictJSONUnmarshal(raw, &b); err != nil {
		return EnrollBundle{}, EnrollPreview{}, fmt.Errorf("invalid enrollment file: %w", err)
	}
	if b.Version != EnrollVersion {
		return EnrollBundle{}, EnrollPreview{}, fmt.Errorf("unsupported enrollment version %d", b.Version)
	}
	if b.ReducerVersion != core.ReducerVersion {
		return EnrollBundle{}, EnrollPreview{}, fmt.Errorf("enrollment file requires Shinpanda reducer v%d (this laptop is v%d)", b.ReducerVersion, core.ReducerVersion)
	}
	if !b.TournamentID.Valid() || !b.InviteID.Valid() || b.BootstrapMain == "" ||
		len(b.BootstrapPub) != ed25519.PublicKeySize || len(b.SignerPub) != ed25519.PublicKeySize ||
		len(b.InviteSeed) != ed25519.SeedSize || len(b.Signature) != ed25519.SignatureSize ||
		!b.Role.Valid() || b.Role == core.RoleMain {
		return EnrollBundle{}, EnrollPreview{}, errors.New("enrollment file is missing required fields or keys")
	}
	wantFP := core.KeyFingerprint(b.BootstrapPub)
	if b.BootstrapFingerprint != wantFP {
		return EnrollBundle{}, EnrollPreview{}, errors.New("enrollment file bootstrap fingerprint mismatch")
	}
	if b.Role == core.RoleDisplay && len(b.PackBytes) > 0 {
		return EnrollBundle{}, EnrollPreview{}, errors.New("display enrollment file must not contain private tournament history")
	}
	if len(b.PackBytes) > 0 {
		sum := sha256.Sum256(b.PackBytes)
		if hex.EncodeToString(sum[:]) != b.PackSHA256 {
			return EnrollBundle{}, EnrollPreview{}, errors.New("enrollment snapshot digest mismatch")
		}
	}
	msg, err := b.signingBytes()
	if err != nil {
		return EnrollBundle{}, EnrollPreview{}, err
	}
	if !ed25519.Verify(b.SignerPub, msg, b.Signature) {
		return EnrollBundle{}, EnrollPreview{}, errors.New("enrollment file signature verification failed")
	}
	preview := EnrollPreview{
		TournamentID:         b.TournamentID,
		TournamentName:       b.TournamentName,
		BootstrapMain:        b.BootstrapMain,
		BootstrapFingerprint: wantFP,
		InviteID:             b.InviteID,
		InviteName:           b.InviteName,
		Role:                 b.Role,
		AssignCourtID:        b.AssignCourtID,
		CreatedAt:            b.CreatedAt,
	}
	return b, preview, nil
}

// AcceptEnrollBundle provisions a fresh station Store from a verified
// .shinpanda-enroll bundle:
//  1. Generates a brand-new local Ed25519 keypair (never copied from USB).
//  2. Atomically provisions st via Store.ProvisionStation.
//  3. Imports the signed initial .ktpack (for non-display stations).
//  4. Signs and writes DeviceInviteClaimed proving possession of both the
//     one-time invite key and this laptop's fresh keypair.
func AcceptEnrollBundle(st *store.Store, raw []byte, localName string, operator string) (EnrollClaimResult, error) {
	b, preview, err := InspectEnrollBundle(raw)
	if err != nil {
		return EnrollClaimResult{}, err
	}
	stationSeed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(stationSeed); err != nil {
		return EnrollClaimResult{}, fmt.Errorf("generate local station key: %w", err)
	}
	stationPriv := ed25519.NewKeyFromSeed(stationSeed)
	stationPub := stationPriv.Public().(ed25519.PublicKey)
	stationDev := core.DerivedDeviceID(stationPub)

	if err := st.ProvisionStation(b.BootstrapMain, b.BootstrapPub, stationDev, stationPub); err != nil {
		return EnrollClaimResult{}, fmt.Errorf("provision station store: %w", err)
	}

	var claimEvt core.Event
	if b.Role != core.RoleDisplay {
		if len(b.PackBytes) == 0 {
			return EnrollClaimResult{}, errors.New("enrollment file is missing initial tournament snapshot")
		}
		if _, err := VerifyAndImportPack(st, b.PackBytes); err != nil {
			return EnrollClaimResult{}, fmt.Errorf("import initial snapshot: %w", err)
		}
		// Verify that SignerPub is actually the replay-authorized Main in the imported snapshot!
		log, _, err := st.RestoreLog(nil)
		if err != nil {
			return EnrollClaimResult{}, err
		}
		state := core.FoldTournament(log, b.BootstrapMain)
		if state.Authority.Main != b.SignerDevice {
			return EnrollClaimResult{}, errors.New("enrollment signer is not the active Main table in the tournament snapshot")
		}
		_, keys, err := st.PublicTrust()
		if err != nil {
			return EnrollClaimResult{}, err
		}
		if hex.EncodeToString(keys[b.SignerDevice]) != hex.EncodeToString(b.SignerPub) {
			return EnrollClaimResult{}, errors.New("enrollment signer key does not match trusted Main key")
		}

		invitePriv := ed25519.NewKeyFromSeed(b.InviteSeed)
		proof, err := core.SignInviteClaim(b.TournamentID, b.InviteID, stationDev, stationPub, invitePriv)
		if err != nil {
			return EnrollClaimResult{}, err
		}
		name := strings.TrimSpace(localName)
		if name == "" {
			name = b.InviteName
		}
		claimEvt, err = st.Write(stationDev, stationPriv, "claim-"+string(b.InviteID)+"-"+string(stationDev), store.EventDraft{
			Type: core.DeviceInviteClaimed,
			Payload: core.DeviceInviteClaim{
				InviteID:    b.InviteID,
				DeviceID:    stationDev,
				PublicKey:   stationPub,
				Name:        name,
				InviteProof: proof,
			},
			Operator: operator,
		}, time.Now().UnixMilli())
		if err != nil {
			return EnrollClaimResult{}, fmt.Errorf("record invite claim: %w", err)
		}
	}

	return EnrollClaimResult{
		Preview:       preview,
		StationDevice: stationDev,
		StationSeed:   stationSeed,
		ClaimEvent:    claimEvt,
	}, nil
}
