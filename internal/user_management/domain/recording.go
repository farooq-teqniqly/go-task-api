package domain

// Recording is the outcome of recording a sighting of a user: UserCreated or UserKnown.
type Recording interface {
	// UserID returns the id of the user that was sighted.
	UserID() UserID
	isRecording()
}

// UserCreated says the sighting was the first one, which created the user.
type UserCreated struct{ ID UserID }

// UserKnown says the user had been seen before.
type UserKnown struct{ ID UserID }

// UserID returns the new user's id.
func (r UserCreated) UserID() UserID { return r.ID }

// UserID returns the known user's id.
func (r UserKnown) UserID() UserID { return r.ID }

func (UserCreated) isRecording() {
	// Marker method: it only makes this type a Recording.
}

func (UserKnown) isRecording() {
	// Marker method: it only makes this type a Recording.
}
