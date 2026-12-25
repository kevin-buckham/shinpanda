package lora

import (
	"sync"
)

// Priority classifies outgoing LoRa payloads into the 5-tier tournament queue.
type Priority uint8

const (
	PriorityAuthority Priority = 0 // P0: MainChanged, CourtDeviceChanged, revocations
	PriorityResult    Priority = 1 // P1: Confirmed bout results (MatchEnded, Fusen, Kiken, Hantei)
	PriorityStructure Priority = 2 // P2: Roster edits, draws, court moves
	PriorityLiveMarks Priority = 3 // P3: Live marks (suspended automatically in Radio Rescue Mode)
	PriorityHeartbeat Priority = 4 // P4: Sync beacons / heartbeats
)

// QueuedMessage is one bounded unit awaiting radio transmission.
type QueuedMessage struct {
	ID             uint32
	Priority       Priority
	Payload        []byte
	TransportAcked bool
	DurableAcked   bool
	Retries        int
}

// PriorityQueue implements the 5-tier LoRa scheduler plus automatic Radio Rescue Mode:
// when consecutive retry count exceeds RescueThreshold, P3 live marks are held back so
// P0 authority changes and P1 confirmed results always win the RF channel.
type PriorityQueue struct {
	mu              sync.Mutex
	items           []*QueuedMessage
	consecutiveFail int
	rescueMode      bool
	rescueThreshold int
}

// NewPriorityQueue creates a 5-tier scheduler with Radio Rescue Mode enabled.
func NewPriorityQueue(rescueThreshold int) *PriorityQueue {
	if rescueThreshold <= 0 {
		rescueThreshold = 3
	}
	return &PriorityQueue{rescueThreshold: rescueThreshold}
}

// MaxQueuedMessages bounds memory growth if a radio link stays offline for hours.
const MaxQueuedMessages = 256

// Enqueue adds a defensive copy of msg to the scheduler (returns false if full,
// oversized, or duplicate message ID).
func (q *PriorityQueue) Enqueue(msg *QueuedMessage) bool {
	if msg == nil || len(msg.Payload) > MaxReassembledBytes {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) >= MaxQueuedMessages {
		return false
	}
	for _, existing := range q.items {
		if existing.ID == msg.ID {
			return false
		}
	}
	cp := *msg
	cp.Payload = append([]byte(nil), msg.Payload...)
	q.items = append(q.items, &cp)
	return true
}

// RecordRetry increments RF retry telemetry and activates Radio Rescue Mode when degraded.
func (q *PriorityQueue) RecordRetry() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.consecutiveFail++
	if q.consecutiveFail >= q.rescueThreshold {
		q.rescueMode = true
	}
}

// RecordSuccess resets consecutive RF failure counters and exits Radio Rescue Mode.
func (q *PriorityQueue) RecordSuccess() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.consecutiveFail = 0
	q.rescueMode = false
}

// RescueMode reports whether Radio Rescue Mode is currently suspending P3 live marks.
func (q *PriorityQueue) RescueMode() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.rescueMode
}

// MarkTransportAck records transport-layer frame receipt (separate from durable persistence!).
func (q *PriorityQueue) MarkTransportAck(id uint32) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, it := range q.items {
		if it.ID == id {
			it.TransportAcked = true
			return
		}
	}
}

// MarkDurableAck marks msgID as durably persisted on Main and removes it from the queue.
func (q *PriorityQueue) MarkDurableAck(id uint32) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, it := range q.items {
		if it.ID == id {
			it.DurableAcked = true
			q.items = append(q.items[:i], q.items[i+1:]...)
			return true
		}
	}
	return false
}

// Next returns an independent copy of the highest-priority eligible message
// (skipping P3 live marks while in Rescue Mode) so callers cannot race with queue mutations.
func (q *PriorityQueue) Next() *QueuedMessage {
	q.mu.Lock()
	defer q.mu.Unlock()
	var best *QueuedMessage
	for _, it := range q.items {
		if it.DurableAcked {
			continue
		}
		if q.rescueMode && it.Priority == PriorityLiveMarks {
			continue
		}
		if best == nil || it.Priority < best.Priority {
			best = it
		}
	}
	if best == nil {
		return nil
	}
	cp := *best
	cp.Payload = append([]byte(nil), best.Payload...)
	return &cp
}

// Pending returns how many messages are still awaiting durable persistence ACK.
func (q *PriorityQueue) Pending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}
