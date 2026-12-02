// Package covers is the image shown at the top of a post.
package covers

import (
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

// StoreCover is a post's new cover image.
type StoreCover struct {
	// Image is the picture, of up to 2 MB.
	Image *web.Upload `json:"image"`
	// Alt describes the picture for readers who can't see it.
	Alt *string `json:"alt"`
}

func (f *StoreCover) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Image, rule.Required, rule.Image, rule.Max(2048)),
		rule.Field(&f.Alt, rule.Max(160)),
	)
}

// Cover is where a post's cover image was stored.
type Cover struct {
	// Path is the image's path on the public disk.
	Path string `json:"path"`
	// Alt describes the picture, when the request said.
	Alt *string `json:"alt"`
}

// Store replaces a post's cover image. Only the post's author may.
func Store(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ChangePost(&post)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[StoreCover]()
	if err != nil {
		return web.Fail(err)
	}

	path, err := form.Image.Store(r, storage.Use("public"), "covers")
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &post, db.Values{"cover": path}); err != nil {
		return web.Fail(err)
	}

	return web.Created(Cover{Path: path, Alt: form.Alt})
}
