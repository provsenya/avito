package model

import "github.com/google/uuid"

type Header struct {
	Key   string
	Value []byte
}
type Message struct {
	Topic      string
	Partition  int32
	Offset     int64
	Key, Value []byte
	Headers    []Header
}

type OutboxEvent struct {
	ID, TripID uuid.UUID
	Type       string
	Payload    []byte
	Attempts   int
}
