// Package lookups finds rows that may not be there.
package lookups

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"fixture/models"
)

func first(ctx context.Context) (models.Ticket, error) {
	return model.Query[models.Ticket]().WhereEq("status", models.Open).First(ctx)
}

// Fails passes the error of a missing row to web.Fail, which answers 404.
func Fails(r *web.Request) *web.Response {
	ticket, err := model.Query[models.Ticket]().First(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(ticket.Subject)
}

// Handled answers 200 with null for a missing row.
func Handled(r *web.Request) *web.Response {
	ticket, err := model.Query[models.Ticket]().First(r)
	if db.IsNotFound(err) {
		return web.JSON(nil)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(ticket.Subject)
}

// HandledInside tests for the missing row once the error is known.
func HandledInside(r *web.Request) *web.Response {
	ticket, err := model.Query[models.Ticket]().Sole(r)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return web.Fail(err)
	}

	return web.JSON(ticket.Subject)
}

// Switched tests for the missing row in a switch.
func Switched(r *web.Request) *web.Response {
	ticket, err := model.Find[models.Ticket](r, 1)
	var missing *db.NotFoundError
	switch {
	case errors.As(err, &missing):
		return web.NoContent()
	case err != nil:
		return web.Fail(err)
	}

	return web.JSON(ticket.Subject)
}

// OnlyMissing answers the missing row itself, and nothing else.
func OnlyMissing(r *web.Request) *web.Response {
	ticket, err := model.Query[models.Ticket]().Find(r, 1)
	if db.IsNotFound(err) {
		return web.Fail(err)
	}

	return web.JSON(ticket.Subject)
}

// Discarded ignores the error.
func Discarded(r *web.Request) *web.Response {
	ticket, _ := model.Query[models.Ticket]().First(r)

	return web.JSON(ticket.Subject)
}

// Replaced fails with an error that a later call returned.
func Replaced(r *web.Request) *web.Response {
	ticket, err := model.Query[models.Ticket]().First(r)
	err = model.Save(r, &ticket)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(ticket.Subject)
}

// Transacted returns the error from a transaction's callback.
func Transacted(r *web.Request) *web.Response {
	err := db.Transaction(r, func(ctx context.Context) error {
		ticket, err := model.Query[models.Ticket]().LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		if ticket.Status == models.Closed {
			return web.Errorf(http.StatusConflict, "The ticket is closed.")
		}

		return model.Save(ctx, &ticket)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Nested finds the row in a helper, and wraps its error.
func Nested(r *web.Request) *web.Response {
	ticket, err := first(r)
	if err != nil {
		return fail(fmt.Errorf("finding the ticket: %w", err))
	}

	return web.JSON(ticket.Subject)
}

func fail(err error) *web.Response { return web.Fail(err) }

// Rendered writes the lookup's error into a new one as text. The new
// error doesn't wrap it, so nothing knows it for a missing row.
func Rendered(r *web.Request) *web.Response {
	ticket, err := first(r)
	if err != nil {
		return web.Fail(fmt.Errorf("finding the ticket: %v", err))
	}

	return web.JSON(ticket.Subject)
}

// Indexed wraps the lookup's error, which its verb picks by number.
func Indexed(r *web.Request) *web.Response {
	ticket, err := first(r)
	if err != nil {
		return web.Fail(fmt.Errorf("%[2]w: ticket %[1]d", 7, err))
	}

	return web.JSON(ticket.Subject)
}

// Padded wraps the lookup's error after a verb whose width is an operand
// too.
func Padded(r *web.Request) *web.Response {
	ticket, err := first(r)
	if err != nil {
		return web.Fail(fmt.Errorf("ticket %*d%%: %w", 6, 7, err))
	}

	return web.JSON(ticket.Subject)
}

// Mixed wraps the error of saving, and writes the lookup's as text.
func Mixed(r *web.Request) *web.Response {
	ticket, err := first(r)
	if err != nil {
		saved := model.Save(r, &ticket)

		return web.Fail(fmt.Errorf("saving a new ticket: %w (after %v)", saved, err))
	}

	return web.JSON(ticket.Subject)
}

// Formatted wraps the lookup's error, or doesn't: its format is chosen
// when the request arrives.
func Formatted(r *web.Request) *web.Response {
	format := "finding the ticket: %v"
	if r.URL.Query().Has("wrap") {
		format = "finding the ticket: %w"
	}
	ticket, err := first(r)
	if err != nil {
		return web.Fail(fmt.Errorf(format, err))
	}

	return web.JSON(ticket.Subject)
}

// Uninvoked declares a lookup that it never passes its error on from.
func Uninvoked(r *web.Request) *web.Response {
	find := func() error {
		_, err := first(r)

		return err
	}
	_ = find

	return web.NoContent()
}

// Found reads a missing user as no user.
func Found(r *web.Request) *web.Response {
	user, err := model.Query[models.User]().First(r)
	found, err := auth.Found(&user, err)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(found)
}

// seeTicket hides a ticket from those who may not see it.
func seeTicket(ctx context.Context, ticket *models.Ticket) auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error {
		if ticket.Status == models.Closed {
			return auth.DenyAsNotFound()
		}
		if ticket.Internal != "" {
			return auth.DenyWithStatus(http.StatusGone)
		}

		return nil
	}
}

// Hidden answers 404 for a ticket the user may not see.
func Hidden(r *web.Request) *web.Response {
	if err := auth.Authorize(r, seeTicket(r, &models.Ticket{})); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// ownTicket looks the owner up, and lets a missing owner fail the request.
func ownTicket(ctx context.Context, ticket *models.Ticket) auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error {
		owner, err := model.Query[models.User]().WhereEq("id", ticket.ID).First(ctx)
		if err != nil {
			return err
		}
		if owner.ID != user.ID {
			return auth.Deny("Only the ticket's owner may do this.")
		}

		return nil
	}
}

// Owned answers 404 when the policy's lookup finds no row.
func Owned(r *web.Request) *web.Response {
	if err := auth.Authorize(r, ownTicket(r, &models.Ticket{})); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// desk is where tickets are handled: someone a policy asks about who
// isn't the request's user.
type desk struct {
	ID int64
}

// handlesTicket looks up who the ticket is assigned to, and lets a missing
// one fail the request.
func handlesTicket(ticket *models.Ticket) func(context.Context, *desk) error {
	return func(ctx context.Context, d *desk) error {
		assignee, err := model.Query[models.User]().WhereEq("id", ticket.ID).First(ctx)
		if err != nil {
			return err
		}
		if assignee.ID != d.ID {
			return auth.Deny("Another desk handles this ticket.")
		}

		return nil
	}
}

// Assigned asks a policy about a desk, and not about the user.
func Assigned(r *web.Request) *web.Response {
	if err := auth.AuthorizeFor(r, &desk{}, handlesTicket(&models.Ticket{})); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Literal fails with an error it builds.
func Literal(r *web.Request) *web.Response {
	if r.Method == http.MethodHead {
		return web.NoContent()
	}

	return web.Fail(&web.Error{Status: http.StatusPaymentRequired, Message: "Pay first."})
}
