package repository

import "context"

type DataStorageRepo[S any] interface {
	FindAll(ctx context.Context) ([]S, error)
	FindByID(ctx context.Context, id string) (*S, error)
	FindByOwnerID(ctx context.Context, userID string) ([]S, error)
	Save(ctx context.Context, s *S) error
	Delete(ctx context.Context, s *S) error
}
