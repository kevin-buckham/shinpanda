// Package store persists tournament and club event logs in SQLite (WAL mode)
// and keeps automatic local backups. It holds no domain logic; derived views
// come from package core.
//
// See docs/DESIGN.md (Data model, Failure modes and recovery).
package store
