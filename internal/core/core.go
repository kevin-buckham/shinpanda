// Package core is the domain model of the Shinpanda kendo tournament system.
//
// Everything here is pure: no I/O, no system clock, no randomness except from
// a recorded seed. State is always derived by folding the append-only event
// log, so any two devices holding the same events derive identical state.
//
// See docs/DESIGN.md (Data model, Tournament structure, Club sessions).
package core
