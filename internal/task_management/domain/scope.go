package domain

// Scope is which tasks a read or delete may act on: every owner's, as EveryOwner, or one
// owner's, as SingleOwner. A nil Scope is not valid.
type Scope interface{ isScope() }

// EveryOwner is the Scope of all tasks, whoever owns them.
type EveryOwner struct{}

// SingleOwner is the Scope of one owner's tasks. Its zero value is not valid.
type SingleOwner struct{ owner OwnerID }

// OwnedBy returns the Scope of owner's tasks.
func OwnedBy(owner OwnerID) SingleOwner { return SingleOwner{owner: owner} }

// Owner returns the user whose tasks are in scope.
func (s SingleOwner) Owner() OwnerID { return s.owner }

func (EveryOwner) isScope() {
	// Empty: it only marks the type as a Scope.
}

func (SingleOwner) isScope() {
	// Empty: it only marks the type as a Scope.
}
