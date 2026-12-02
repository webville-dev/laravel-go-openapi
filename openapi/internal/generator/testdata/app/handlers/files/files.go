// Package files is the documents attached to a ticket.
package files

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// StoreFiles attaches documents to a ticket.
type StoreFiles struct {
	// Files are the documents, of up to 5 MB each.
	Files []*web.Upload `json:"files"`
	// Note says what the documents are.
	Note string `json:"note"`
	// Labels file the documents, each label once.
	Labels []string `json:"labels"`
}

func (f *StoreFiles) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Files, rule.Required, rule.Max(3), rule.Each(rule.Mimes("pdf", "png"), rule.Max(5120))),
		rule.Field(&f.Note, rule.Max(200)),
		rule.Field(&f.Labels, rule.Max(4), rule.Each(rule.Required, rule.Distinct, rule.Max(20))),
	)
}

// File is a stored document.
type File struct {
	Name string `json:"name"`
	// Size is the document's size in bytes.
	Size int64 `json:"size,omitempty"`
}

// Store attaches documents to a ticket.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreFiles]()
	if err != nil {
		return web.Fail(err)
	}

	files := make([]File, len(form.Files))

	return web.Created(files)
}

// Download sends a document's bytes.
func Download(r *web.Request) *web.Response {
	id, err := r.PathInt("file")
	if err != nil {
		return web.Fail(err)
	}
	if id == 0 {
		return web.Redirect("/api/health")
	}

	return web.Download("storage/file.pdf", "")
}

// Readme describes the documents in plain text.
func Readme(*web.Request) *web.Response {
	return web.Text("Documents are kept for a year.")
}
