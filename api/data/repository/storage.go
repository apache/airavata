package repository

import "context"

type DataStorageRepo[S any] interface {
	FindByID(ctx context.Context, id string) (*S, error)
}

// StorageLookup finds a storage by ID when the storage type is only known at run
// time. The result is the typed storage pointer (for example *model.SCPDataStorage),
// or nil with an error when there is none.
type StorageLookup interface {
	FindByID(ctx context.Context, id string) (any, error)
}

// LookupOf adapts a typed FindByID, such as a repository's method value, to a
// StorageLookup.
func LookupOf[S any](find func(ctx context.Context, id string) (*S, error)) StorageLookup {
	return storageLookup[S](find)
}

type storageLookup[S any] func(ctx context.Context, id string) (*S, error)

func (f storageLookup[S]) FindByID(ctx context.Context, id string) (any, error) {
	s, err := f(ctx, id)
	if err != nil || s == nil {
		// A nil *S in an interface would not compare equal to nil.
		return nil, err
	}
	return s, nil
}
