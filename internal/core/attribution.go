package core

import (
	"slices"
	"unicode/utf8"
)

// PersonReference describes a person as recorded at the time of entry. The issuer
// and subject together identify an external account. DisplayName is a snapshot.
type PersonReference struct {
	UserID      string `json:"user_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Issuer      string `json:"issuer,omitempty"`
	Subject     string `json:"subject,omitempty"`
}

func (p PersonReference) valid() bool {
	return utf8.ValidString(p.UserID) && utf8.ValidString(p.DisplayName) &&
		utf8.ValidString(p.Issuer) && utf8.ValidString(p.Subject) &&
		(p.Issuer == "") == (p.Subject == "")
}

// ApprovalReference links a person's approval to an evidence record. Verification
// is performed by the system that issued the receipt. A claim grants no authority.
type ApprovalReference struct {
	Person      PersonReference `json:"person"`
	Method      string          `json:"method,omitempty"`
	EvidenceRef string          `json:"evidence_ref,omitempty"`
}

// Attribution supplements the operator initials in the signed envelope.
type Attribution struct {
	Actor     PersonReference     `json:"actor"`
	Approvals []ApprovalReference `json:"approvals,omitempty"`
}

func (a *Attribution) valid() bool {
	if a == nil {
		return true
	}
	if !a.Actor.valid() {
		return false
	}
	for _, proof := range a.Approvals {
		if !proof.Person.valid() || !utf8.ValidString(proof.Method) || !utf8.ValidString(proof.EvidenceRef) {
			return false
		}
	}
	return true
}

func (a *Attribution) clone() *Attribution {
	if a == nil {
		return nil
	}
	return &Attribution{Actor: a.Actor, Approvals: slices.Clone(a.Approvals)}
}

func (a *Attribution) equal(b *Attribution) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Actor == b.Actor && slices.Equal(a.Approvals, b.Approvals)
}
