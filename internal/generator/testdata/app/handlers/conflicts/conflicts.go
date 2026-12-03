// Package conflicts refuses requests that clash with a project's state.
package conflicts

import (
	"net/http"

	"go.laravel.com/web"
)

// Archive archives a project.
func Archive(r *web.Request) *web.Response {
	switch key := r.PathValue("project"); key {
	case "":
		return web.Abort(http.StatusForbidden)
	case "old":
		return web.Abortf(http.StatusConflict, "Project %s is already archived.", key)
	case "busy":
		return web.Fail(web.Errorf(http.StatusConflict, "%[1]d%% of project %[2]q's tasks are open.", 40, key))
	}

	return web.NoContent()
}
