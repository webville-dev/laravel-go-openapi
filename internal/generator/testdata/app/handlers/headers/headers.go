// Package headers sets response headers each way the generator reads.
package headers

import (
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"fixture/models"
)

// queue is a header's name held in a constant.
const queue = "X-Queue"

// Job is a piece of queued work.
type Job struct {
	ID int64 `json:"id"`
}

// Tier is the plan a request is counted under.
type Tier string

const (
	Free Tier = "free"
	Paid Tier = "paid"
)

// Chained sets a header on the response as it builds it.
func Chained(r *web.Request) *web.Response {
	return web.JSON(Job{}).WithHeader("X-Queue", "default")
}

// Later sets headers on a response it holds in a variable.
func Later(r *web.Request) *web.Response {
	res := web.JSON(Job{})
	if r.Header.Get("X-Debug") != "" {
		res.Header.Set("X-Trace", "on")
		res.Header.Add("X-Trace", "verbose")
	}
	res.WithHeader("X-Region", r.Header.Get("X-Region"))

	return res
}

// Either sets one header to a value that depends on the request.
func Either(r *web.Request) *web.Response {
	res := web.JSON(Job{})
	if r.Header.Get("X-Fast") != "" {
		res.WithHeader("X-Lane", "fast")
	} else {
		res.WithHeader("X-Lane", "slow")
	}

	return res
}

// Both answers one status on two paths, and sets the header on each.
func Both(r *web.Request) *web.Response {
	if r.Header.Get("X-Fast") != "" {
		return web.JSON(Job{}).WithHeader("X-Lane", "fast")
	}

	return web.JSON(Job{}).WithHeader("X-Lane", "slow").WithHeader("X-Slow", "1")
}

// Empty answers without a body.
func Empty(r *web.Request) *web.Response {
	return web.NoContent().WithHeader("X-Deleted", "1")
}

// Busy turns the request away for a while.
func Busy(r *web.Request) *web.Response {
	if r.Header.Get("X-Busy") != "" {
		return web.Abort(http.StatusServiceUnavailable).WithHeader("Retry-After", "120")
	}

	return web.NoContent()
}

// Locked fails with an error that carries its own headers.
func Locked(r *web.Request) *web.Response {
	if r.Header.Get("X-Lock") != "" {
		return web.Fail(&web.Error{Status: http.StatusLocked, Header: http.Header{"X-Lock-Owner": {"ops"}}})
	}

	return web.NoContent()
}

// Missing fails with the error of a missing row, and says more in a header.
func Missing(r *web.Request) *web.Response {
	ticket, err := model.Find[models.Ticket](r, 1)
	if err != nil {
		return web.Fail(err).WithHeader("X-Searched", "tickets")
	}

	return web.JSON(ticket)
}

// respond answers with a value.
func respond(value any) *web.Response {
	return web.JSON(value)
}

// Helped sets a header, named by a constant, on a helper's response.
func Helped(r *web.Request) *web.Response {
	return respond(Job{}).WithHeader(queue, "bulk")
}

// tagged answers with a header of the caller's naming.
func tagged(name string) *web.Response {
	return web.JSON(Job{}).WithHeader(name, "1")
}

// Named has a helper set the header it names.
func Named(r *web.Request) *web.Response {
	return tagged("X-Tagged")
}

// Cased spells one header two ways.
func Cased(r *web.Request) *web.Response {
	if r.Header.Get("X-Low") != "" {
		return web.JSON(Job{}).WithHeader("x-queue", "low")
	}

	return web.JSON(Job{}).WithHeader("X-Queue", "high")
}

// Moved sends the client elsewhere.
func Moved(r *web.Request) *web.Response {
	return web.Redirect("/api/health")
}

// Returned sends the client back where it came from.
func Returned(r *web.Request) *web.Response {
	return web.Back()
}

// Saved sends a file to be saved.
func Saved(r *web.Request) *web.Response {
	return web.Download("storage/report.csv", "")
}

// Shown sends a file to be shown.
func Shown(r *web.Request) *web.Response {
	return web.File("storage/report.csv")
}

// Purged answers the 404 of a file that isn't there itself as well.
func Purged(r *web.Request) *web.Response {
	if r.Header.Get("X-Purged") == "" {
		return web.Download("storage/report.csv", "")
	}

	return web.Abort(http.StatusNotFound).WithHeader("X-Reason", "purged")
}

// Cookie sets a cookie, which isn't a header to document.
func Cookie(r *web.Request) *web.Response {
	return web.JSON(Job{}).
		WithCookie(&http.Cookie{Name: "seen", Value: "1"}).
		WithoutCookie("old").
		WithHeader("Set-Cookie", "a=b")
}

// Plain sets no header.
func Plain(r *web.Request) *web.Response {
	return web.JSON(Job{})
}

// Guarded answers 403 itself, as the middleware in front of it may.
func Guarded(r *web.Request) *web.Response {
	switch r.Header.Get("X-Mode") {
	case "deny":
		return web.Abort(http.StatusForbidden)
	case "clash":
		return web.Abort(http.StatusConflict)
	}

	return web.JSON(Job{})
}

// Counted says in directives what its headers are.
//
//openapi:header 200 X-Total-Count int "How many jobs there are."
//openapi:header 200 X-Page int
//openapi:header 200 X-Queue "The queue the jobs are on."
//openapi:header 200 X-Tier Tier
//openapi:header 200 X-Checked-At time.Time
//openapi:header * X-Cost float64 "What the request cost."
func Counted(r *web.Request) *web.Response {
	if r.Header.Get("X-Empty") != "" {
		return web.Abort(http.StatusConflict)
	}
	page := 1

	return web.JSON([]Job{}).WithHeader("X-Page", strconv.Itoa(page)).WithHeader("X-Queue", "default")
}

// Unread sets headers that can't be read.
func Unread(r *web.Request) *web.Response {
	name := r.Header.Get("X-Echo")
	res := web.JSON(Job{}).WithHeader(name, "1")
	res = res.WithHeader("X-Reassigned", "1")
	if r.Header.Get("X-Opaque") != "" {
		return web.Fail(r.Context().Err()).WithHeader("X-Failed", "1")
	}
	if r.Header.Get("X-Teapot") != "" {
		return web.JSON(Job{}).WithStatus(len(name)).WithHeader("X-Sized", "1")
	}
	if r.Header.Get("X-Held") != "" {
		return web.Fail(&web.Error{Status: http.StatusGone, Header: held()})
	}

	return decorate(res)
}

// held builds an error's headers where they can't be read.
func held() http.Header {
	return http.Header{"X-Held": {time.Now().String()}}
}

// decorate sets a header on a response that was built elsewhere.
func decorate(res *web.Response) *web.Response {
	return res.WithHeader("X-Decorated", "1")
}
