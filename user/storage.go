package user

import (
	"context"

	goComMgo "github.com/mdblp/go-db/v3/mongo"

	"github.com/mdblp/shoreline/token"
)

type Storage interface {
	goComMgo.Storage
	UpsertUser(ctx context.Context, user *User) error
	FindUser(ctx context.Context, user *User) (*User, error)
	FindUsers(ctx context.Context, user *User) ([]*User, error)
	AddToken(ctx context.Context, token *token.SessionToken) error
	FindTokenByID(ctx context.Context, id string) (*token.SessionToken, error)
	RemoveTokenByID(ctx context.Context, id string) error
}
