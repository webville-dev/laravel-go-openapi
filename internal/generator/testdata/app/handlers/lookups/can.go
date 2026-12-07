package lookups

import (
	"context"
	"fmt"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"fixture/models"
)

// seeOwned looks up the owner and may also deny as 404 or 410.
func seeOwned(ticket *models.Ticket) auth.Ability[models.User] {
	return func(ctx context.Context, user *models.User) error {
		owner, err := model.Query[models.User]().WhereEq("id", ticket.ID).First(ctx)
		if err != nil {
			return err
		}
		if ticket.Internal != "" {
			return auth.DenyWithStatus(http.StatusGone)
		}
		if owner.ID != user.ID {
			return auth.DenyAsNotFound()
		}

		return nil
	}
}

// restrictedTicket denies with an explicit Denial literal.
func restrictedTicket(ticket *models.Ticket) auth.Ability[models.User] {
	return func(_ context.Context, _ *models.User) error {
		if ticket.Status == models.Closed {
			return &auth.Denial{Status: http.StatusUnavailableForLegalReasons}
		}

		return nil
	}
}

// wrappedDenial wraps its denials with fmt.Errorf.
func wrappedDenial(ticket *models.Ticket) auth.Ability[models.User] {
	return func(_ context.Context, _ *models.User) error {
		if ticket.Status == models.Closed {
			return fmt.Errorf("ticket hidden: %w", auth.DenyAsNotFound())
		}
		if ticket.Internal != "" {
			return fmt.Errorf("ticket restricted: %w", &auth.Denial{Status: http.StatusUnavailableForLegalReasons})
		}

		return nil
	}
}

// dynamicDenial denies with a status chosen at run time.
func dynamicDenial(status int) auth.Ability[models.User] {
	return func(_ context.Context, _ *models.User) error {
		return auth.DenyWithStatus(status)
	}
}

// AuthorizeDenialLiteral authorizes with a policy that returns a Denial literal.
func AuthorizeDenialLiteral(r *web.Request) *web.Response {
	if err := auth.Authorize(r, restrictedTicket(&models.Ticket{})); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// AuthorizeAborted answers 403 itself instead of passing the policy's error to web.Fail.
func AuthorizeAborted(r *web.Request) *web.Response {
	if err := auth.Authorize(r, seeTicket(r, &models.Ticket{})); err != nil {
		return web.Abort(http.StatusForbidden)
	}

	return web.NoContent()
}

// DirectDenyAsNotFound fails directly with auth.DenyAsNotFound.
func DirectDenyAsNotFound(r *web.Request) *web.Response {
	if r.Method == http.MethodHead {
		return web.NoContent()
	}

	return web.Fail(auth.DenyAsNotFound())
}

// DirectDenyWithStatus fails directly with auth.DenyWithStatus.
func DirectDenyWithStatus(r *web.Request) *web.Response {
	if r.Method == http.MethodHead {
		return web.NoContent()
	}

	return web.Fail(auth.DenyWithStatus(http.StatusGone))
}

// DirectDeny fails directly with auth.Deny.
func DirectDeny(r *web.Request) *web.Response {
	if r.Method == http.MethodHead {
		return web.NoContent()
	}

	return web.Fail(auth.Deny("Not allowed."))
}

// DirectAllow fails directly with auth.Allow.
func DirectAllow(r *web.Request) *web.Response {
	if err := auth.Allow(r.Method == http.MethodHead); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// DirectDenialLiteral fails directly with an auth.Denial literal.
func DirectDenialLiteral(r *web.Request) *web.Response {
	if r.Method == http.MethodHead {
		return web.NoContent()
	}

	return web.Fail(&auth.Denial{Status: http.StatusUnavailableForLegalReasons})
}

// AuthorizeZeroStatusDenial authorizes with a Denial literal that sets no Status.
func AuthorizeZeroStatusDenial(r *web.Request) *web.Response {
	if err := auth.Authorize(r, func(_ context.Context, _ *models.User) error {
		return &auth.Denial{Message: "No status."}
	}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// AuthorizeHandledNotFound handles a missing row, leaving DenyAsNotFound intact.
func AuthorizeHandledNotFound(r *web.Request) *web.Response {
	err := auth.Authorize(r, seeOwned(&models.Ticket{}))
	if db.IsNotFound(err) {
		return web.NoContent()
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// AuthorizeHandledLookupOnly handles the policy's missing row so no 404 reaches web.Fail.
func AuthorizeHandledLookupOnly(r *web.Request) *web.Response {
	err := auth.Authorize(r, ownTicket(r, &models.Ticket{}))
	if db.IsNotFound(err) {
		return web.NoContent()
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// AuthorizeWrappedDenial authorizes with a policy that wraps its denials with fmt.Errorf.
func AuthorizeWrappedDenial(r *web.Request) *web.Response {
	if err := auth.Authorize(r, wrappedDenial(&models.Ticket{})); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// DirectDenialHeader sets a header on a direct web.Fail of a denial.
func DirectDenialHeader(r *web.Request) *web.Response {
	if r.Method == http.MethodHead {
		return web.NoContent()
	}

	return web.Fail(auth.DenyAsNotFound()).WithHeader("X-Hidden", "1")
}

// AuthorizeDynamicDeny authorizes with a policy whose DenyWithStatus isn't a constant.
func AuthorizeDynamicDeny(r *web.Request) *web.Response {
	if err := auth.Authorize(r, dynamicDenial(int(r.ContentLength))); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
