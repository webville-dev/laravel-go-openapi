package middleware

import (
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"fixture/models"
)

// RequireTeam lets requests through only when X-Team matches team.
//
//openapi:response 402 "The team's billing account is past due."
//openapi:header * X-Team-Scope "The team scope checked for the request."
func RequireTeam(team string) web.MiddlewareFunc {
	return func(r *web.Request, next web.Next) *web.Response {
		if r.Header.Get("X-Team") != team {
			return web.Abortf(http.StatusForbidden, "Wrong team.")
		}

		return next(r).WithHeader("X-Team", team)
	}
}

// Ops is a package-level variable holding a factory's closure, which is
// named RequireTeam.func1 rather than init.funcN.
var Ops = RequireTeam("ops")

// LoadModel is a generic middleware factory whose closure emits only a 404
// from First without building a schema for M.
func LoadModel[M any]() web.MiddlewareFunc {
	return func(r *web.Request, next web.Next) *web.Response {
		if _, err := model.Query[M]().First(r); err != nil {
			return web.Fail(err)
		}

		return next(r)
	}
}

// AmbiguousMiddleware has a doubtful middleware literal ahead of two live ones.
func AmbiguousMiddleware() (web.MiddlewareFunc, web.MiddlewareFunc) {
	if false {
		_ = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
			return web.Abort(http.StatusTeapot)
		})
	}
	first := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		return web.Abort(http.StatusPaymentRequired)
	})
	second := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		return web.Abort(http.StatusConflict)
	})

	return first, second
}

// WrappedStandard uses web.WrapMiddleware, whose closure has the wrong
// signature for Laravel middleware analysis.
func WrappedStandard() web.Middleware {
	return web.WrapMiddleware(func(next http.Handler) http.Handler {
		return next
	})
}

// NonMiddlewareHelper has a 2-argument closure whose second parameter isn't
// web.Next.
func NonMiddlewareHelper() func(*web.Request, int) *web.Response {
	return func(r *web.Request, code int) *web.Response {
		return web.Abort(http.StatusTeapot)
	}
}

// NamedFunc1MW has a real method literally named func1.
type NamedFunc1MW struct{}

func (*NamedFunc1MW) func1(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("X-Key") == "" {
		return web.Abort(http.StatusUnauthorized)
	}

	return next(r)
}

var (
	_ = Ops
	_ = LoadModel[models.User]()
	_ = LoadModel[models.Ticket]()
	_ = (*NamedFunc1MW).func1
)
