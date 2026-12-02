// Package apitokens authenticates API clients by their bearer token.
package apitokens

import (
	"crypto/sha256"
	"encoding/hex"

	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// User returns the user whose API token the request carries.
func User(r *web.Request) (*models.User, error) {
	token := r.BearerToken()
	if token == "" {
		return nil, nil
	}

	user, err := model.Query[models.User]().WhereEq("api_token", Hash(token)).First(r)

	return auth.Found(&user, err)
}

// Hash returns the hash that a token is stored as.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}
