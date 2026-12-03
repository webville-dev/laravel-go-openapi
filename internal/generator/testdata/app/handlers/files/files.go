// Package files is the documents attached to a ticket.
package files

import (
	"io"
	"iter"

	"go.laravel.com/storage"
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

// Stored sends an attachment from the disk, as whatever it was stored as.
func Stored(r *web.Request) *web.Response {
	return web.DiskDownload(storage.From(r), r.PathValue("path"), "")
}

// Inline shows a stored report in the browser.
func Inline(r *web.Request) *web.Response {
	return web.DiskFile(storage.From(r), "reports/monthly.pdf").WithStatus(203)
}

// Export streams the files as a spreadsheet.
func Export(r *web.Request) *web.Response {
	return web.StreamDownload("files.csv", func(w io.Writer) error { return nil })
}

// Invoice sends a file whose type the handler names.
func Invoice(r *web.Request) *web.Response {
	res := web.Download("storage/invoice.bin", "").WithHeader("Content-Type", "application/pdf; charset=binary")

	return res
}

// All streams every file as one JSON array.
func All(r *web.Request) *web.Response {
	var files iter.Seq2[File, error]

	return web.StreamJSON(files)
}

// Log streams text as it is written.
func Log(r *web.Request) *web.Response {
	return web.Stream(func(w io.Writer) error { return nil })
}

// Events streams server-sent events.
func Events(r *web.Request) *web.Response {
	return web.StreamEvents(func(send func(web.Event) error) error { return nil })
}

// Either answers JSON for a file's details, or the file itself.
func Either(r *web.Request) *web.Response {
	if r.WantsJSON() {
		return web.JSON(File{})
	}

	return web.DiskFile(storage.From(r), r.PathValue("path"))
}
