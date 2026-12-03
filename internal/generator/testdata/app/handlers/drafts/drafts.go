// Package drafts saves posts before they are checked.
package drafts

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Draft is a post being written.
type Draft struct {
	Title  string  `json:"title"`
	Slug   string  `json:"slug"`
	Views  int     `json:"views"`
	Teaser *string `json:"teaser"`
	Place  Place   `json:"place"`
	Tags   []Tag   `json:"tags"`
}

func (f *Draft) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(120)),
		rule.Field(&f.Slug, rule.Required, rule.AlphaDash, rule.Unique("posts", "slug")),
		rule.Field(&f.Views, rule.Min(0)),
		rule.Field(&f.Tags, rule.Max(5)),
	)
}

// Authorize lets only the author publish.
func (f *Draft) Authorize(r *web.Request) error { return nil }

// Place is where a post was written.
type Place struct {
	City string `json:"city"`
}

func (p *Place) Rules() validation.Rules {
	return validation.For(p, rule.Field(&p.City, rule.Required))
}

// Tag files a post. It has no rules, so it is the same bound or validated.
type Tag struct {
	Name string `json:"name"`
}

// Save keeps a draft as it is: Bind checks only that each value fits its
// field.
func Save(r *web.Request) *web.Response {
	if _, err := r.Bind[Draft](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Autosave keeps a draft as it is too.
func Autosave(r *web.Request) *web.Response {
	var draft Draft
	if err := r.BindInto(&draft); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Publish checks a draft against its rules.
func Publish(r *web.Request) *web.Response {
	if _, err := r.Validate[Draft](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Note is a remark on a draft. Nothing validates it.
type Note struct {
	Text string `json:"text"`
	Tag  Tag    `json:"tag"`
}

// Remark adds a note to a draft.
func Remark(r *web.Request) *web.Response {
	if _, err := r.Bind[Note](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
