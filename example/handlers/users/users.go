// Package users is the accounts of the people who write posts.
package users

import (
	"go.laravel.com/web"

	"app/models"
)

// Me shows the user that the API token belongs to.
func Me(r *web.Request) *web.Response {
	return web.JSON(r.User[models.User]())
}
