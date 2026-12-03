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
	return func(user *models.User) error {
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
	return func(user *models.User) error {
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

// Literal fails with an error it builds.
func Literal(r *web.Request) *web.Response {
	if r.Method == http.MethodHead {
		return web.NoContent()
	}

	return web.Fail(&web.Error{Status: http.StatusPaymentRequired, Message: "Pay first."})
}
