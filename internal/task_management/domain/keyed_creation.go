package domain

import "context"

// KeyedCreation is a creation that a caller may safely repeat.
type KeyedCreation struct {
	Key     IdempotencyKey
	Request RequestFingerprint
	// New makes the task. It is called only if Key has not been used, so that a retry is
	// answered without repeating the checks the first request passed. Its error is returned
	// as it is, and leaves the key unused.
	New func(ctx context.Context) (*Task, error)
}

// KeyedOutcome is what became of a KeyedCreation: Created, Replayed, KeyReused or
// CreationInProgress.
type KeyedOutcome interface{ isKeyedOutcome() }

// Created says that the task was made and stored under the key.
type Created struct{ Task *Task }

// Replayed says that the key had already made this request's task. Task is as it was when
// created, whatever has happened to it since.
type Replayed struct{ Task *Task }

// KeyReused says that the key was used for a different request.
type KeyReused struct{}

// CreationInProgress says that another creation with the key has not finished.
type CreationInProgress struct{}

func (Created) isKeyedOutcome() {
	// Empty: it only marks the type as a KeyedOutcome.
}

func (Replayed) isKeyedOutcome() {
	// Empty: it only marks the type as a KeyedOutcome.
}

func (KeyReused) isKeyedOutcome() {
	// Empty: it only marks the type as a KeyedOutcome.
}

func (CreationInProgress) isKeyedOutcome() {
	// Empty: it only marks the type as a KeyedOutcome.
}
