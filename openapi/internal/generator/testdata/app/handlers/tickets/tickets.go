// Package tickets is the requests for help that customers open.
package tickets

import (
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"fixture/models"
)

// Index lists a team's tickets, oldest first.
func Index(r *web.Request) *web.Response {
	filters, err := r.Query[Filters]()
	if err != nil {
		return web.Fail(err)
	}

	page, err := model.Query[models.Ticket]().WhereEq("team", filters.Team).OrderBy("id").CursorPaginate(r, r.Page(25))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(page)
}

// Recent lists the newest tickets without counting them all.
func Recent(r *web.Request) *web.Response {
	page, err := model.Query[models.Ticket]().OrderByDesc("id").SimplePaginate(r, r.PageNamed("p", 10))
	if err != nil {
		return web.Fail(err)
	}

	return respond(page)
}

// respond answers with any value, as a helper that many handlers share.
func respond(value any) *web.Response {
	return web.JSON(value)
}

// Show shows a ticket and what the user may do with it.
//
// The ticket is found by its reference, not its ID.
func Show(r *web.Request) *web.Response {
	ticket, err := model.FromRoute[models.Ticket](r, "ticket")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"data":      ticket,
		"can_close": ticket.Status == models.Open,
		"watchers":  []string{},
	})
}

// Store opens a ticket, which is worked on later.
func Store(r *web.Request) *web.Response {
	var form StoreTicket
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}
	if form.Quantity > 50 {
		return web.Abortf(http.StatusConflict, "The queue is full.")
	}

	ticket := models.Ticket{Subject: form.Subject}

	return web.JSON(ticket).WithStatus(http.StatusAccepted).WithHeader("X-Queue", "default")
}

// Update changes a ticket.
func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[UpdateTicket]()
	if err != nil {
		return web.Fail(err)
	}
	_ = form

	res := web.JSON(models.Ticket{ID: id})

	return res.WithStatus(http.StatusOK)
}

// Close closes a ticket.
//
// Deprecated: update the ticket's status instead.
func Close(r *web.Request) *web.Response {
	ticket, err := model.FromRouteBy[models.Ticket](r, "ticket", "id")
	if err != nil {
		return web.Fail(err)
	}
	if ticket.Status == models.Closed {
		return web.Abort(http.StatusConflict)
	}

	return web.NoContent()
}

// Stats counts tickets in ways decided at run time.
func Stats(r *web.Request) *web.Response {
	stats := map[string]any{}
	for _, status := range []models.Status{models.Open, models.Closed} {
		stats[string(status)] = 0
	}

	return web.JSON(stats)
}

// Rename renames a ticket, with rules that depend on the request.
func Rename(r *web.Request) *web.Response {
	form, err := r.Validate[Dynamic]()
	if err != nil {
		return web.Fail(err)
	}

	return created(form.Name)
}

// created answers 201 through a helper whose caller sets the status.
func created(name string) *web.Response {
	return respond(Envelope[string]{Data: name}).WithStatus(http.StatusCreated)
}

// Envelope wraps a value in a data key.
type Envelope[T any] struct {
	Data T `json:"data"`
}

// Controller handles routes with methods.
type Controller struct{}

// Export lists every ticket in an envelope.
func (c *Controller) Export(r *web.Request) *web.Response {
	tickets, err := model.Query[models.Ticket]().Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(wrap(tickets))
}

func wrap[T any](value T) Envelope[T] {
	return Envelope[T]{Data: value}
}
