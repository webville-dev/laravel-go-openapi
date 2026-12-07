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

// findOwner looks up the ticket's owner and never denies.
func findOwner(ticket *models.Ticket) auth.Ability[models.User] {
	return func(ctx context.Context, _ *models.User) error {
		_, err := model.Query[models.User]().WhereEq("id", ticket.ID).First(ctx)

		return err
	}
}

// guestSee denies a guest or user with 404 or 410.
func guestSee(ticket *models.Ticket) auth.GuestAbility[models.User] {
	return func(_ context.Context, _ *models.User) error {
		if ticket.Status == models.Closed {
			return auth.DenyAsNotFound()
		}
		if ticket.Internal != "" {
			return auth.DenyWithStatus(http.StatusGone)
		}

		return nil
	}
}

// guestOwn looks up a row and may also deny with 410.
func guestOwn(ticket *models.Ticket) auth.GuestAbility[models.User] {
	return func(ctx context.Context, user *models.User) error {
		owner, err := model.Query[models.User]().WhereEq("id", ticket.ID).First(ctx)
		if err != nil {
			return err
		}
		if user == nil || owner.ID != user.ID {
			return auth.DenyWithStatus(http.StatusGone)
		}

		return nil
	}
}

// CanDenyOnly asks Can about a policy that only denies.
func CanDenyOnly(r *web.Request) *web.Response {
	ok, err := auth.Can(r, seeTicket(r, &models.Ticket{}))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// CanLookupOnly asks Can about a policy that only returns a lookup error.
func CanLookupOnly(r *web.Request) *web.Response {
	ok, err := auth.Can(r, findOwner(&models.Ticket{}))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// CanLookupAndDeny asks Can about a policy that both looks up a row and denies.
func CanLookupAndDeny(r *web.Request) *web.Response {
	ok, err := auth.Can(r, seeOwned(&models.Ticket{}))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// CanDenialLiteral asks Can about a policy that returns a Denial literal.
func CanDenialLiteral(r *web.Request) *web.Response {
	ok, err := auth.Can(r, restrictedTicket(&models.Ticket{}))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// AllowsDenyOnly asks Allows about a policy that only denies.
func AllowsDenyOnly(r *web.Request) *web.Response {
	ok, err := auth.Allows(r, &models.User{}, seeTicket(r, &models.Ticket{}))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// AllowsLookup asks Allows about a policy that looks up a row and denies.
func AllowsLookup(r *web.Request) *web.Response {
	ok, err := auth.Allows(r, &desk{}, handlesTicket(&models.Ticket{}))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// AllowedDenyOnly calls Allowed on an Ability that only denies.
func AllowedDenyOnly(r *web.Request) *web.Response {
	ok, err := seeTicket(r, &models.Ticket{}).Allowed(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// AllowedLookup calls Allowed on an Ability that looks up a row and denies.
func AllowedLookup(r *web.Request) *web.Response {
	ok, err := ownTicket(r, &models.Ticket{}).Allowed(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// AllowedHeld calls Allowed on an Ability held in a local variable.
func AllowedHeld(r *web.Request) *web.Response {
	ability := ownTicket(r, &models.Ticket{})
	ok, err := ability.Allowed(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// GuestAllowedDenyOnly calls Allowed on a GuestAbility that only denies.
func GuestAllowedDenyOnly(r *web.Request) *web.Response {
	ok, err := guestSee(&models.Ticket{}).Allowed(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// GuestAllowedLookup calls Allowed on a GuestAbility that looks up a row and denies.
func GuestAllowedLookup(r *web.Request) *web.Response {
	ok, err := guestOwn(&models.Ticket{}).Allowed(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// AllowedConverted calls Allowed on a function literal converted to Ability.
func AllowedConverted(r *web.Request) *web.Response {
	ok, err := auth.Ability[models.User](func(ctx context.Context, _ *models.User) error {
		if _, err := model.Query[models.User]().First(ctx); err != nil {
			return err
		}

		return auth.DenyAsNotFound()
	}).Allowed(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}

// CanIgnoredError discards the error returned by Can.
func CanIgnoredError(r *web.Request) *web.Response {
	ok, _ := auth.Can(r, seeOwned(&models.Ticket{}))

	return web.JSON(map[string]bool{"ok": ok})
}

// CanWrappedDenial asks Can about a policy that wraps its denials with fmt.Errorf.
func CanWrappedDenial(r *web.Request) *web.Response {
	ok, err := auth.Can(r, wrappedDenial(&models.Ticket{}))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": ok})
}
