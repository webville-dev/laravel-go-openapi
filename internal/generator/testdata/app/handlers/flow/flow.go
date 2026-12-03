// Package flow answers through helpers that are told what to answer.
package flow

import (
	"net/http"

	"go.laravel.com/web"

	"fixture/models"
)

const isNew = true

// respond answers 201 for a user who was just added, and 200 otherwise.
func respond(r *web.Request, user models.User, created bool) *web.Response {
	if created {
		return web.Created(user)
	}

	return web.JSON(user)
}

// either is respond with an else.
func either(user models.User, created bool) *web.Response {
	if !created {
		return web.JSON(user)
	} else {
		return web.Created(user)
	}
}

// forward passes on what it was told.
func forward(r *web.Request, created bool) *web.Response {
	return respond(r, models.User{}, created)
}

// flipped changes its mind, so what it was told says nothing.
func flipped(r *web.Request, created bool) *web.Response {
	if r.Method == http.MethodPost {
		created = !created
	}
	if created {
		return web.Created(models.User{})
	}

	return web.JSON(models.User{})
}

// by answers as its mode says.
func by(mode string, strict bool) *web.Response {
	if mode == "none" && !strict {
		return web.NoContent()
	}

	switch mode {
	case "queued":
		return web.JSON(models.User{}).WithStatus(http.StatusAccepted)
	case "done", "ready":
		return web.JSON(models.User{})
	case "gone":
		return web.Abort(http.StatusGone)
	default:
		return web.Redirect("/")
	}
}

func Store(r *web.Request) *web.Response  { return respond(r, models.User{}, true) }
func Show(r *web.Request) *web.Response   { return respond(r, models.User{}, false) }
func Create(r *web.Request) *web.Response { return respond(r, models.User{}, isNew) }
func Upsert(r *web.Request) *web.Response { return respond(r, models.User{}, r.Method == "POST") }

func StoreEither(r *web.Request) *web.Response { return either(models.User{}, true) }
func ShowEither(r *web.Request) *web.Response  { return either(models.User{}, false) }
func Forward(r *web.Request) *web.Response     { return forward(r, true) }
func Flipped(r *web.Request) *web.Response     { return flipped(r, true) }

func Queued(r *web.Request) *web.Response  { return by("queued", true) }
func Ready(r *web.Request) *web.Response   { return by("ready", true) }
func Unknown(r *web.Request) *web.Response { return by("other", true) }
func None(r *web.Request) *web.Response    { return by("none", false) }
func Mode(r *web.Request) *web.Response    { return by(r.PathValue("mode"), false) }

// Local folds a local that is assigned once, and reads past a return in a
// function literal, which ends only the literal.
func Local(r *web.Request) *web.Response {
	done := true
	check := func() bool {
		return r.Method == http.MethodGet
	}
	if !done || !check() && false {
		return web.Abort(http.StatusTeapot)
	}
	if done {
		return web.JSON(models.User{})
	}

	return web.Created(models.User{})
}
