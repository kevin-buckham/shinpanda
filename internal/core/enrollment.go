package core

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// StationRole classifies the permissions granted to an enrolled station.
// Court ownership stays exclusively on Court.DeviceID (single source of truth).
type StationRole string

const (
	RoleMain    StationRole = "main"
	RoleStandby StationRole = "standby"
	RoleHelper  StationRole = "helper"
	RoleCourt   StationRole = "court"
	RoleSpare   StationRole = "spare"
	RoleDisplay StationRole = "display"
)

// Valid reports whether r is a recognized station role.
func (r StationRole) Valid() bool {
	switch r {
	case RoleMain, RoleStandby, RoleHelper, RoleCourt, RoleSpare, RoleDisplay:
		return true
	default:
		return false
	}
}

// DerivedDeviceID deterministically derives a Phase 3 device ID from its
// Ed25519 public key so two distinct keys can never claim the same DeviceID.
func DerivedDeviceID(pub ed25519.PublicKey) DeviceID {
	sum := sha256.Sum256(pub)
	return DeviceID("dev-" + hex.EncodeToString(sum[:8]))
}

// KeyFingerprint returns a short, human-readable 8-character uppercase hex
// fingerprint (XXXX-XXXX) for visual out-of-band comparison on first USB contact.
func KeyFingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	h := strings.ToUpper(hex.EncodeToString(sum[:4]))
	return h[:4] + "-" + h[4:]
}

// DeviceEnrollment records the replay-verified status of a station identity.
type DeviceEnrollment struct {
	DeviceID   DeviceID    `json:"device_id"`
	PublicKey  []byte      `json:"public_key"`
	Name       string      `json:"name"`
	Role       StationRole `json:"role"`
	Revision   EventID     `json:"revision"`
	Revoked    bool        `json:"revoked,omitempty"`
	ThroughSeq uint64      `json:"through_seq,omitempty"`
}

// DeviceEnrollmentPayload is the signed payload of DeviceEnrolled.
// Only current Authority.Main may emit DeviceEnrolled.
type DeviceEnrollmentPayload struct {
	DeviceID         DeviceID    `json:"device_id"`
	PublicKey        []byte      `json:"public_key,omitempty"`
	Name             string      `json:"name,omitempty"`
	Role             StationRole `json:"role,omitempty"`
	ExpectedRevision EventID     `json:"expected_revision,omitempty"`
	Revoked          bool        `json:"revoked,omitempty"`
	ThroughSeq       uint64      `json:"through_seq,omitempty"`
}

// DeviceInvite is the payload of DeviceInviteIssued (authored by Main).
// It authorizes a one-time invite public key to admit exactly one locally
// generated station keypair via DeviceInviteClaimed, keeping USB enrollment
// single-trip without ever putting a reusable station private key on a USB stick.
type DeviceInvite struct {
	InviteID           EntityID    `json:"invite_id"`
	InviteKey          []byte      `json:"invite_key"`
	Name               string      `json:"name"`
	Role               StationRole `json:"role"`
	AssignCourtID      EntityID    `json:"assign_court_id,omitempty"`
	CourtPrevDevice    DeviceID    `json:"court_prev_device,omitempty"`
	CourtThroughSeq    uint64      `json:"court_through_seq,omitempty"`
	ExpectedAssignment EventID     `json:"expected_assignment,omitempty"`
}

// IssuedInvite tracks a Main-signed one-time invite in TournamentState.
type IssuedInvite struct {
	Invite    DeviceInvite `json:"invite"`
	IssuedBy  EventID      `json:"issued_by"`
	ClaimedBy DeviceID     `json:"claimed_by,omitempty"`
	ClaimEvt  EventID      `json:"claim_event,omitzero"`
}

// DeviceInviteClaim is the payload of DeviceInviteClaimed (authored by the
// joining station with its own fresh local Ed25519 keypair).
type DeviceInviteClaim struct {
	InviteID    EntityID `json:"invite_id"`
	DeviceID    DeviceID `json:"device_id"`
	PublicKey   []byte   `json:"public_key"`
	Name        string   `json:"name,omitempty"`
	InviteProof []byte   `json:"invite_proof"`
}

// SignInviteClaim signs the detached proof binding a locally generated station
// identity to a specific tournament and one-time invite.
func SignInviteClaim(tournamentID EntityID, inviteID EntityID, device DeviceID, stationPub ed25519.PublicKey, invitePriv ed25519.PrivateKey) ([]byte, error) {
	if !tournamentID.Valid() || !inviteID.Valid() || device == "" ||
		len(stationPub) != ed25519.PublicKeySize || len(invitePriv) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid invite claim signing parameters")
	}
	return ed25519.Sign(invitePriv, inviteClaimMessage(tournamentID, inviteID, device, stationPub)), nil
}

func inviteClaimMessage(tournamentID, inviteID EntityID, device DeviceID, stationPub ed25519.PublicKey) []byte {
	body, _ := json.Marshal([4]string{
		string(tournamentID),
		string(inviteID),
		string(device),
		hex.EncodeToString(stationPub),
	})
	return append([]byte("shinpanda-invite-claim-v1\n"), body...)
}

// VerifyInviteClaim checks the detached invite proof against the issued invite key.
func VerifyInviteClaim(tournamentID EntityID, claim DeviceInviteClaim, invitePub ed25519.PublicKey) bool {
	if !tournamentID.Valid() || !claim.InviteID.Valid() || claim.DeviceID == "" ||
		len(claim.PublicKey) != ed25519.PublicKeySize || len(invitePub) != ed25519.PublicKeySize ||
		len(claim.InviteProof) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(invitePub, inviteClaimMessage(tournamentID, claim.InviteID, claim.DeviceID, claim.PublicKey), claim.InviteProof)
}

// InboxItem captures a validly signed event that could not be auto-applied
// because of a role cutoff, stale court assignment, duplicate invite claim,
// or competing Main promotion. Nothing is silently dropped.
type InboxItem struct {
	EventID EventID   `json:"event_id"`
	Device  DeviceID  `json:"device"`
	Type    EventType `json:"type"`
	MatchID EntityID  `json:"match_id,omitempty"`
	CourtID EntityID  `json:"court_id,omitempty"`
	Summary string    `json:"summary"`
	Reason  string    `json:"reason"`
}

// ResultAdoption is the payload of ResultAdopted (authored by Main) to adopt
// either a stranded ReviewInbox result or a completed offline Whiteboard bout
// with durable source deduplication and full audit provenance.
type ResultAdoption struct {
	MatchID            EntityID        `json:"match_id"`
	RedID              EntityID        `json:"red_id,omitempty"`
	WhiteID            EntityID        `json:"white_id,omitempty"`
	SourceTournamentID EntityID        `json:"source_tournament_id,omitempty"`
	SourceEventID      EventID         `json:"source_event_id"`
	SourceMatchID      EntityID        `json:"source_match_id,omitempty"`
	Outcome            RecordedOutcome `json:"outcome"`
	Score              *BoutScore      `json:"score,omitempty"`
	Scorecard          *[]ScoreMark    `json:"scorecard,omitempty"`
	ScoreUnreported    bool            `json:"score_unreported,omitempty"`
	Note               string          `json:"note,omitempty"`
}

func adoptionDedupKey(sourceTournament EntityID, sourceEvent EventID) string {
	return string(sourceTournament) + "|" + sourceEvent.String()
}

// authorityCutoffs stores deterministic per-tenure, per-court, and per-device
// sequence cutoffs discovered during the authority pre-pass.
type authorityCutoffs struct {
	// mainCutoffs records the highest allowed Main-role sequence for a device
	// in a specific Main tenure (so A -> B -> A transfers never lock out A's new tenure).
	mainCutoffs map[mainCutoffKey]uint64
	// courtCutoffs records the highest allowed sequence for (court, assignment, device)
	// when a CourtDeviceChanged event carried ThroughSeq.
	courtCutoffs map[courtCutoffKey]uint64
	// deviceCutoffs records the highest allowed sequence for a revoked device.
	deviceCutoffs map[DeviceID]uint64
	// roleCutoffs records the highest allowed sequence for a downgraded (device, oldRole).
	roleCutoffs map[roleCutoffKey]uint64
	// supersededAssignments records (courtID, expectedAssignment) pairs that Main
	// explicitly reassigned via CourtDeviceChanged, so a slow-clock delayed
	// DeviceInviteClaimed can never preempt Main's reassignment.
	supersededAssignments map[courtAssignKey]bool
	// matchForceCutoffs records the highest allowed sequence for a source court
	// device on a specific (matchID, pre-force OwnerGeneration) when Main emits
	// OwnershipForced, preventing offline earlier-HLC results from beating a force.
	matchForceCutoffs map[matchForceCutoffKey]uint64
}

type matchForceCutoffKey struct {
	matchID         EntityID
	ownerGeneration EventID
	device          DeviceID
}

type courtAssignKey struct {
	courtID    EntityID
	assignment EventID
}

type mainCutoffKey struct {
	tenure EventID
	device DeviceID
}

type roleCutoffKey struct {
	device   DeviceID
	role     StationRole
	revision EventID
}

type courtCutoffKey struct {
	courtID    EntityID
	assignment EventID
	device     DeviceID
}

func (c authorityCutoffs) clone() authorityCutoffs {
	out := authorityCutoffs{}
	if len(c.mainCutoffs) > 0 {
		out.mainCutoffs = make(map[mainCutoffKey]uint64, len(c.mainCutoffs))
		for k, v := range c.mainCutoffs {
			out.mainCutoffs[k] = v
		}
	}
	if len(c.courtCutoffs) > 0 {
		out.courtCutoffs = make(map[courtCutoffKey]uint64, len(c.courtCutoffs))
		for k, v := range c.courtCutoffs {
			out.courtCutoffs[k] = v
		}
	}
	if len(c.deviceCutoffs) > 0 {
		out.deviceCutoffs = make(map[DeviceID]uint64, len(c.deviceCutoffs))
		for k, v := range c.deviceCutoffs {
			out.deviceCutoffs[k] = v
		}
	}
	if len(c.roleCutoffs) > 0 {
		out.roleCutoffs = make(map[roleCutoffKey]uint64, len(c.roleCutoffs))
		for k, v := range c.roleCutoffs {
			out.roleCutoffs[k] = v
		}
	}
	if len(c.supersededAssignments) > 0 {
		out.supersededAssignments = make(map[courtAssignKey]bool, len(c.supersededAssignments))
		for k, v := range c.supersededAssignments {
			out.supersededAssignments[k] = v
		}
	}
	if len(c.matchForceCutoffs) > 0 {
		out.matchForceCutoffs = make(map[matchForceCutoffKey]uint64, len(c.matchForceCutoffs))
		for k, v := range c.matchForceCutoffs {
			out.matchForceCutoffs[k] = v
		}
	}
	return out
}

func (c *authorityCutoffs) setMatchForceCutoff(matchID EntityID, gen EventID, dev DeviceID, throughSeq uint64) {
	if !matchID.Valid() || dev == "" {
		return
	}
	if c.matchForceCutoffs == nil {
		c.matchForceCutoffs = map[matchForceCutoffKey]uint64{}
	}
	key := matchForceCutoffKey{matchID: matchID, ownerGeneration: gen, device: dev}
	if existing, ok := c.matchForceCutoffs[key]; !ok || throughSeq < existing {
		c.matchForceCutoffs[key] = throughSeq
	}
}

func (c *authorityCutoffs) setMainCutoff(tenure EventID, dev DeviceID, throughSeq uint64, enforce bool) {
	if (!enforce && throughSeq == 0) || dev == "" {
		return
	}
	if c.mainCutoffs == nil {
		c.mainCutoffs = map[mainCutoffKey]uint64{}
	}
	key := mainCutoffKey{tenure: tenure, device: dev}
	if existing, ok := c.mainCutoffs[key]; !ok || throughSeq < existing {
		c.mainCutoffs[key] = throughSeq
	}
}

func (c *authorityCutoffs) markAssignmentSuperseded(courtID EntityID, assignment EventID) {
	if courtID == "" || !assignment.Valid() {
		return
	}
	if c.supersededAssignments == nil {
		c.supersededAssignments = map[courtAssignKey]bool{}
	}
	c.supersededAssignments[courtAssignKey{courtID: courtID, assignment: assignment}] = true
}

func (c *authorityCutoffs) setRoleCutoff(dev DeviceID, role StationRole, revision EventID, throughSeq uint64, enforce bool) {
	if (!enforce && throughSeq == 0) || dev == "" || role == "" {
		return
	}
	if c.roleCutoffs == nil {
		c.roleCutoffs = map[roleCutoffKey]uint64{}
	}
	key := roleCutoffKey{device: dev, role: role, revision: revision}
	if existing, ok := c.roleCutoffs[key]; !ok || throughSeq < existing {
		c.roleCutoffs[key] = throughSeq
	}
}

func (c *authorityCutoffs) setCourtCutoff(courtID EntityID, assignment EventID, dev DeviceID, throughSeq uint64, enforce bool) {
	if (!enforce && throughSeq == 0) || courtID == "" || dev == "" {
		return
	}
	if c.courtCutoffs == nil {
		c.courtCutoffs = map[courtCutoffKey]uint64{}
	}
	key := courtCutoffKey{courtID: courtID, assignment: assignment, device: dev}
	if existing, ok := c.courtCutoffs[key]; !ok || throughSeq < existing {
		c.courtCutoffs[key] = throughSeq
	}
}

func (c *authorityCutoffs) setDeviceCutoff(dev DeviceID, throughSeq uint64, enforce bool) {
	if (!enforce && throughSeq == 0) || dev == "" {
		return
	}
	if c.deviceCutoffs == nil {
		c.deviceCutoffs = map[DeviceID]uint64{}
	}
	if existing, ok := c.deviceCutoffs[dev]; !ok || throughSeq < existing {
		c.deviceCutoffs[dev] = throughSeq
	}
}

func (s *TournamentState) recordInbox(e Event, matchID, courtID EntityID, reason string) {
	summary := string(e.Type)
	if matchID != "" {
		summary += " (" + string(matchID) + ")"
	}
	s.ReviewInbox = append(s.ReviewInbox, InboxItem{
		EventID: e.ID,
		Device:  e.ID.Device,
		Type:    e.Type,
		MatchID: matchID,
		CourtID: courtID,
		Summary: summary,
		Reason:  reason,
	})
}

func (s *TournamentState) deviceRevoked(dev DeviceID, seq uint64) bool {
	if s.Devices != nil {
		if d, ok := s.Devices[dev]; ok && d.Revoked {
			// seq == 0 queries current revocation status (for designation, recovery
			// proofs, or successor checks that do not consume a writer sequence).
			if seq == 0 || d.ThroughSeq == 0 || seq > d.ThroughSeq {
				return true
			}
		}
	}
	if cutoff, ok := s.cutoffs.deviceCutoffs[dev]; ok && seq > cutoff {
		return true
	}
	return false
}

func (s *TournamentState) mainCutOff(dev DeviceID, seq uint64) bool {
	if cutoff, ok := s.cutoffs.mainCutoffs[mainCutoffKey{tenure: s.Authority.Tenure, device: dev}]; ok && seq > cutoff {
		return true
	}
	return false
}

func (s *TournamentState) roleCutOff(dev DeviceID, role StationRole, seq uint64) bool {
	var rev EventID
	if d, ok := s.Devices[dev]; ok {
		rev = d.Revision
	}
	if cutoff, ok := s.cutoffs.roleCutoffs[roleCutoffKey{device: dev, role: role, revision: rev}]; ok && seq > cutoff {
		return true
	}
	return false
}

func (s *TournamentState) isEnrolledActive(dev DeviceID) bool {
	if s.Tournament.ProtocolVersion < 2 {
		// Legacy Phase 1–2 compatibility: only explicitly revoked devices are denied.
		if d, ok := s.Devices[dev]; ok {
			return !d.Revoked
		}
		return true
	}
	d, ok := s.Devices[dev]
	return ok && !d.Revoked
}

func (s *TournamentState) deviceRole(dev DeviceID) StationRole {
	if d, ok := s.Devices[dev]; ok && !d.Revoked {
		return d.Role
	}
	return ""
}

func (s *TournamentState) canRegisterOrEditRoster(e Event, main DeviceID) bool {
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		return false
	}
	if e.ID.Device == main && !s.mainCutOff(e.ID.Device, e.ID.Seq) {
		return true
	}
	if !s.isEnrolledActive(e.ID.Device) {
		return false
	}
	role := s.deviceRole(e.ID.Device)
	if s.roleCutOff(e.ID.Device, role, e.ID.Seq) {
		return false
	}
	switch role {
	case RoleStandby, RoleHelper:
		return true
	case RoleDisplay, RoleSpare:
		return false
	default:
		return s.courtDevice(e.ID.Device)
	}
}

func (s *TournamentState) applyDeviceEnrolled(e Event, main DeviceID) error {
	if e.ID.Device != main {
		return fmt.Errorf("main table required for %s", e.Type)
	}
	if s.mainCutOff(e.ID.Device, e.ID.Seq) || s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		reason := "Main authority moved; enrollment exceeded handoff cutoff"
		s.recordInbox(e, "", "", reason)
		return errors.New(reason)
	}
	p, err := decode[DeviceEnrollmentPayload](e)
	if err != nil {
		return err
	}
	if p.DeviceID == "" || !utf8.ValidString(string(p.DeviceID)) {
		return errors.New("enrollment requires a valid device ID")
	}
	if s.Devices == nil {
		s.Devices = map[DeviceID]DeviceEnrollment{}
	}
	existing, exists := s.Devices[p.DeviceID]
	if !exists {
		if len(p.PublicKey) != ed25519.PublicKeySize {
			return errors.New("initial device enrollment requires a 32-byte Ed25519 public key")
		}
		if s.Tournament.ProtocolVersion >= 2 && p.DeviceID != main {
			wantID := DerivedDeviceID(p.PublicKey)
			if p.DeviceID != wantID {
				return fmt.Errorf("Phase 3 device ID %q must match derived key ID %q", p.DeviceID, wantID)
			}
		}
		if !p.Role.Valid() {
			return fmt.Errorf("invalid station role %q", p.Role)
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			return errors.New("device enrollment requires a station name")
		}
		// Prevent duplicate public key under another device ID.
		for otherID, other := range s.Devices {
			if otherID != p.DeviceID && bytes.Equal(other.PublicKey, p.PublicKey) {
				return fmt.Errorf("public key is already enrolled for %q", otherID)
			}
		}
		s.Devices[p.DeviceID] = DeviceEnrollment{
			DeviceID:   p.DeviceID,
			PublicKey:  slices.Clone(p.PublicKey),
			Name:       name,
			Role:       p.Role,
			Revision:   e.ID,
			Revoked:    p.Revoked,
			ThroughSeq: p.ThroughSeq,
		}
		if p.Revoked {
			s.cutoffs.setDeviceCutoff(p.DeviceID, p.ThroughSeq, s.Tournament.ProtocolVersion >= 2)
		}
		return nil
	}

	// Updating or revoking an existing enrollment.
	if p.ExpectedRevision.Valid() && p.ExpectedRevision != existing.Revision {
		return errors.New("stale device enrollment revision")
	}
	if len(p.PublicKey) > 0 && !bytes.Equal(p.PublicKey, existing.PublicKey) {
		return errors.New("cannot change public key for an enrolled device")
	}
	if p.Name != "" {
		existing.Name = strings.TrimSpace(p.Name)
	}
	if p.Role != "" {
		if !p.Role.Valid() {
			return fmt.Errorf("invalid station role %q", p.Role)
		}
		if p.Role != existing.Role {
			s.cutoffs.setRoleCutoff(p.DeviceID, existing.Role, existing.Revision, p.ThroughSeq, s.Tournament.ProtocolVersion >= 2)
			if s.emittedCutoffs != nil {
				s.emittedCutoffs.setRoleCutoff(p.DeviceID, existing.Role, existing.Revision, p.ThroughSeq, s.Tournament.ProtocolVersion >= 2)
			}
		}
		existing.Role = p.Role
	}
	if p.Revoked {
		if p.DeviceID == main {
			return errors.New("cannot revoke the active main table")
		}
		existing.Revoked = true
		existing.ThroughSeq = p.ThroughSeq
		s.cutoffs.setDeviceCutoff(p.DeviceID, p.ThroughSeq, s.Tournament.ProtocolVersion >= 2)
		if s.emittedCutoffs != nil {
			s.emittedCutoffs.setDeviceCutoff(p.DeviceID, p.ThroughSeq, s.Tournament.ProtocolVersion >= 2)
		}
		// If the revoked device was designated standby, clear the standby slot.
		if s.Authority.Backup == p.DeviceID {
			s.Authority.Backup = ""
		}
	}
	existing.Revision = e.ID
	s.Devices[p.DeviceID] = existing
	return nil
}

func (s *TournamentState) applyInviteIssued(e Event, main DeviceID) error {
	if e.ID.Device != main {
		return fmt.Errorf("main table required for %s", e.Type)
	}
	if s.mainCutOff(e.ID.Device, e.ID.Seq) || s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		reason := "Main authority moved; invite issuance exceeded handoff cutoff"
		s.recordInbox(e, "", "", reason)
		return errors.New(reason)
	}
	p, err := decode[DeviceInvite](e)
	if err != nil {
		return err
	}
	if !p.InviteID.Valid() || len(p.InviteKey) != ed25519.PublicKeySize || !p.Role.Valid() || p.Role == RoleMain || strings.TrimSpace(p.Name) == "" {
		return errors.New("invalid device invite parameters")
	}
	if p.AssignCourtID != "" {
		c, ok := s.Courts[p.AssignCourtID]
		if !ok {
			return errors.New("invite references unknown court")
		}
		if p.ExpectedAssignment.Valid() && c.AssignmentEvent.Valid() && p.ExpectedAssignment != c.AssignmentEvent {
			return errors.New("invite references stale court assignment")
		}
	}
	if s.Invites == nil {
		s.Invites = map[EntityID]IssuedInvite{}
	}
	if _, exists := s.Invites[p.InviteID]; exists {
		return fmt.Errorf("invite %s already exists", p.InviteID)
	}
	p.Name = strings.TrimSpace(p.Name)
	p.InviteKey = slices.Clone(p.InviteKey)
	s.Invites[p.InviteID] = IssuedInvite{
		Invite:   p,
		IssuedBy: e.ID,
	}
	return nil
}

func (s *TournamentState) applyInviteClaimed(e Event) error {
	p, err := decode[DeviceInviteClaim](e)
	if err != nil {
		return err
	}
	inv, ok := s.Invites[p.InviteID]
	if !ok {
		reason := "Invite claim references unknown invite"
		s.recordInbox(e, "", "", reason)
		return errors.New(reason)
	}
	if inv.ClaimedBy != "" {
		reason := fmt.Sprintf("Enrollment file already claimed by %s; duplicate claim from %s requires Main review", inv.ClaimedBy, e.ID.Device)
		s.recordInbox(e, "", inv.Invite.AssignCourtID, reason)
		return errors.New(reason)
	}
	if p.DeviceID != e.ID.Device || len(p.PublicKey) != ed25519.PublicKeySize {
		return errors.New("invite claim device ID or public key mismatch")
	}
	if s.Tournament.ProtocolVersion >= 2 && p.DeviceID != DerivedDeviceID(p.PublicKey) {
		return errors.New("invite claim device ID must match derived public key ID")
	}
	if !VerifyInviteClaim(s.Tournament.ID, p, inv.Invite.InviteKey) {
		reason := "Invalid invite claim proof"
		s.recordInbox(e, "", inv.Invite.AssignCourtID, reason)
		return errors.New(reason)
	}
	if s.Devices == nil {
		s.Devices = map[DeviceID]DeviceEnrollment{}
	}
	if _, exists := s.Devices[p.DeviceID]; exists {
		return fmt.Errorf("device %q is already enrolled", p.DeviceID)
	}
	for otherID, other := range s.Devices {
		if bytes.Equal(other.PublicKey, p.PublicKey) {
			return fmt.Errorf("public key already enrolled for %q", otherID)
		}
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = inv.Invite.Name
	}
	s.Devices[p.DeviceID] = DeviceEnrollment{
		DeviceID:  p.DeviceID,
		PublicKey: slices.Clone(p.PublicKey),
		Name:      name,
		Role:      inv.Invite.Role,
		Revision:  e.ID,
	}
	inv.ClaimedBy = p.DeviceID
	inv.ClaimEvt = e.ID
	s.Invites[p.InviteID] = inv

	// If the invite pre-assigned a court, validate ExpectedAssignment and
	// CourtPrevDevice BEFORE transferring ownership so a delayed invite can
	// never steal a court that was reassigned in the meantime!
	if inv.Invite.AssignCourtID != "" {
		if c, ok := s.Courts[inv.Invite.AssignCourtID]; ok {
			staleAssign := inv.Invite.ExpectedAssignment.Valid() && c.AssignmentEvent != inv.Invite.ExpectedAssignment
			staleOwner := inv.Invite.CourtPrevDevice != "" && c.DeviceID != inv.Invite.CourtPrevDevice
			supersededByMain := inv.Invite.ExpectedAssignment.Valid() && s.cutoffs.supersededAssignments[courtAssignKey{courtID: c.ID, assignment: inv.Invite.ExpectedAssignment}]
			if staleAssign || staleOwner || supersededByMain {
				dev := s.Devices[p.DeviceID]
				dev.Role = RoleSpare
				s.Devices[p.DeviceID] = dev
				s.recordInbox(e, "", c.ID, fmt.Sprintf("Delayed enrollment invite for %s arrived after court was reassigned; enrolled as spare for Head Table assignment", c.Name))
			} else {
				if c.DeviceID != "" {
					s.cutoffs.setCourtCutoff(c.ID, c.AssignmentEvent, c.DeviceID, inv.Invite.CourtThroughSeq, s.Tournament.ProtocolVersion >= 2)
					if s.emittedCutoffs != nil {
						s.emittedCutoffs.setCourtCutoff(c.ID, c.AssignmentEvent, c.DeviceID, inv.Invite.CourtThroughSeq, s.Tournament.ProtocolVersion >= 2)
					}
				}
				c.DeviceID = p.DeviceID
				c.AssignmentEvent = e.ID
				s.Courts[c.ID] = c
			}
		}
	}
	return nil
}

func (s *TournamentState) applyResultAdoption(e Event, main DeviceID) error {
	if e.ID.Device != main {
		return fmt.Errorf("main table required for %s", e.Type)
	}
	if s.mainCutOff(e.ID.Device, e.ID.Seq) || s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		reason := "Main authority moved; result adoption exceeded handoff cutoff"
		s.recordInbox(e, "", "", reason)
		return errors.New(reason)
	}
	p, err := decode[ResultAdoption](e)
	if err != nil {
		return err
	}
	if !p.MatchID.Valid() || !p.SourceEventID.Valid() {
		return errors.New("result adoption requires a valid match ID and source event ID")
	}
	if p.SourceTournamentID != "" && !p.SourceTournamentID.Valid() {
		return errors.New("invalid source tournament ID")
	}
	if s.AdoptedSources == nil {
		s.AdoptedSources = map[string]EventID{}
	}
	dedupKey := adoptionDedupKey(p.SourceTournamentID, p.SourceEventID)
	if prev, dup := s.AdoptedSources[dedupKey]; dup {
		return fmt.Errorf("source result %s was already adopted by %s", p.SourceEventID, prev)
	}
	if s.OmittedMatches[p.MatchID] {
		return errors.New("this assignment was closed after a withdrawal")
	}
	m, ok := s.Matches[p.MatchID]
	if !ok {
		m, err = s.scheduledBout(p.MatchID, e)
		if err != nil {
			return err
		}
	}
	superseding := e.Supersedes != nil && m.Result != nil && *e.Supersedes == m.ResultEvent
	if m.Result != nil && !superseding {
		return errors.New("match already has a confirmed result; supersede the active result to update it")
	}
	if e.Supersedes != nil && !superseding {
		return errors.New("superseding result adoption must reference the active result for this match")
	}
	if m.Rules == nil {
		rules := s.effectiveBoutRules(m)
		m.Rules = &rules
	}
	var score BoutScore
	var officialCard []ScoreMark
	if p.ScoreUnreported {
		if p.Score != nil || p.Scorecard != nil {
			return errors.New("unreported score conflicts with supplied totals or marks")
		}
	} else if p.Scorecard != nil {
		tallied, err := tallyCard(m, *p.Scorecard, EventID{})
		if err != nil {
			return err
		}
		if p.Score != nil && *p.Score != tallied {
			return errors.New("score and scorecard disagree")
		}
		score = tallied
		officialCard = slices.Clone(*p.Scorecard)
	} else if p.Score != nil {
		score = *p.Score
	}
	if err := p.Outcome.ValidateScore(m.RedID, m.WhiteID, score, *m.Rules); err != nil {
		return err
	}
	before := m.revision()
	result := deriveResult(m.RedID, m.WhiteID, score, p.Outcome, *m.Rules, p.ScoreUnreported)
	sourceKind := "adopted"
	if p.SourceTournamentID != "" {
		sourceKind = "whiteboard"
	}
	m.Score = score
	m.OfficialScorecard = officialCard
	m.ResultSource = sourceKind
	m.Result = &result
	outcomeCopy := p.Outcome
	m.Outcome = &outcomeCopy
	if p.Outcome.Kind == OutcomeKiken {
		m.InjuryEvent = e.ID
	} else {
		m.InjuryEvent = EventID{}
	}
	m.ResultEvent = e.ID
	m.ResultHLC = e.HLC
	m.InterruptedTakeover = false
	if !superseding {
		m.FirstResultEvent = e.ID
		m.FirstResultHLC = e.HLC
	}
	op := strings.TrimSpace(e.Operator)
	if !superseding {
		m.ConfirmedOperator = op
	}
	m.LatestOperator = op
	note := strings.TrimSpace(p.Note)
	if note == "" {
		if p.SourceTournamentID != "" {
			note = fmt.Sprintf("Adopted from Whiteboard %s (%s)", p.SourceTournamentID, p.SourceEventID)
		} else {
			note = fmt.Sprintf("Adopted reported result %s", p.SourceEventID)
		}
	}
	m.Corrections = append(m.Corrections, ScoreCorrection{
		Source:      sourceKind,
		Note:        note,
		Event:       e.ID,
		Initials:    op,
		Attribution: e.Attribution.clone(),
		Before:      before,
		After:       m.revision(),
	})
	for _, flag := range result.Flags {
		s.Diagnostics = append(s.Diagnostics, Diagnostic{e.ID, flag})
	}
	s.setMatch(m)
	s.AdoptedSources[dedupKey] = e.ID
	s.refreshSchedule(e.ID)
	return nil
}

// DiscoverEnrolledKeys scans verified accepted events in a Log (starting from
// bootstrap) and returns all replay-authorized DeviceID -> PublicKey bindings
// (both direct DeviceEnrolled and valid DeviceInviteClaimed).
// Used by Store.ImportVerified to resolve enrollments arrival-order-independently.
func DiscoverEnrolledKeys(log *Log, bootstrap DeviceID) KeyRing {
	state := FoldTournament(log, bootstrap)
	out := make(KeyRing, len(state.Devices))
	for id, dev := range state.Devices {
		if len(dev.PublicKey) == ed25519.PublicKeySize {
			out[id] = slices.Clone(dev.PublicKey)
		}
	}
	return out
}

// DiscoverInviteClaimCandidates inspects candidate events for ANY
// DeviceInviteClaimed whose detached InviteProof verifies against ANY validly
// issued invite in canonical replay—intentionally ignoring whether the invite
// already has a winner so competing claims from two laptops are ALWAYS
// discovered, persisted, and resolved deterministically in canonical replay
// regardless of arrival order!
func DiscoverInviteClaimCandidates(log *Log, bootstrap DeviceID, candidates []Event) KeyRing {
	state := FoldTournament(log, bootstrap)
	if !state.Tournament.ID.Valid() || len(state.Invites) == 0 {
		return nil
	}
	out := KeyRing{}
	for _, e := range candidates {
		if e.Type != DeviceInviteClaimed {
			continue
		}
		p, err := decode[DeviceInviteClaim](e)
		if err != nil || p.DeviceID != e.ID.Device || len(p.PublicKey) != ed25519.PublicKeySize {
			continue
		}
		if state.Tournament.ProtocolVersion >= 2 && p.DeviceID != DerivedDeviceID(p.PublicKey) {
			continue
		}
		inv, ok := state.Invites[p.InviteID]
		if !ok {
			continue
		}
		if !VerifyInviteClaim(state.Tournament.ID, p, inv.Invite.InviteKey) {
			continue
		}
		if err := Verify(e, p.PublicKey); err != nil {
			continue
		}
		out[p.DeviceID] = slices.Clone(p.PublicKey)
	}
	return out
}
