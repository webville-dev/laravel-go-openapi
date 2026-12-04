// Package inline validates with rules that the handler passes, which
// Laravel runs in place of the form's own Rules method.
package inline

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Squad is a group of people with seats.
type Squad struct {
	Name  string `json:"name"`
	Seats int    `json:"seats"`
}

func (s *Squad) Rules() validation.Rules {
	return validation.For(s,
		rule.Field(&s.Name, rule.Required, rule.Max(50)),
		rule.Field(&s.Seats, rule.Required, rule.Min(1)),
	)
}

// Lead is who runs a squad. Its rules are its own wherever it is held.
type Lead struct {
	Email string `json:"email"`
}

func (l *Lead) Rules() validation.Rules {
	return validation.For(l, rule.Field(&l.Email, rule.Required, rule.Email))
}

// Audit says why a change was made. Its rules are its own where it is
// embedded.
type Audit struct {
	Reason string `json:"reason"`
}

func (a *Audit) Rules() validation.Rules {
	return validation.For(a, rule.Field(&a.Reason, rule.Required))
}

// Filter chooses squads.
type Filter struct {
	Term  string `json:"term"`
	Limit int    `json:"limit"`
}

func (f *Filter) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Term, rule.Required),
		rule.Field(&f.Limit, rule.Between(1, 100)),
	)
}

// Create validates a squad by its own rules.
func Create(r *web.Request) *web.Response {
	if _, err := r.Validate[Squad](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Store validates a struct that has no rules of its own.
func Store(r *web.Request) *web.Response {
	var form struct {
		Name  string `json:"name"`
		Seats int    `json:"seats"`
		Lead  Lead   `json:"lead"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Name, rule.Required, rule.Max(120)),
		rule.Field(&form.Seats, rule.Min(1)).Label("seat count"),
	); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Rename validates a squad by the handler's rules, and not its own.
func Rename(r *web.Request) *web.Response {
	var squad Squad
	if err := r.ValidateInto(&squad, rule.Field(&squad.Name, rule.Required, rule.Max(80))); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Bagged validates into a named error bag.
func Bagged(r *web.Request) *web.Response {
	var form struct {
		Audit
		Code string `json:"code"`
	}
	if err := r.ValidateInInto("squad", &form, rule.Field(&form.Code, rule.Required, rule.Size(6))); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Index reads a query string by the handler's rules.
func Index(r *web.Request) *web.Response {
	var query struct {
		Owner string `json:"owner"`
		Limit int    `json:"limit"`
	}
	if err := r.QueryInto(&query,
		rule.Field(&query.Owner, rule.Required, rule.UUID),
		rule.Field(&query.Limit, rule.Between(1, 100)),
	); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Search reads a filter by the handler's rules, and not its own.
func Search(r *web.Request) *web.Response {
	filter := Filter{Limit: 20}
	if err := r.QueryInto(&filter, rule.Field(&filter.Term, rule.Max(40))); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Spread passes rules that are chosen when the request arrives.
func Spread(r *web.Request) *web.Response {
	var squad Squad
	fields := []validation.FieldRules{rule.Field(&squad.Name, rule.Required)}
	if r.IsJSON() {
		fields = append(fields, rule.Field(&squad.Seats, rule.Min(1)))
	}
	if err := r.ValidateInto(&squad, fields...); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Held passes a field's rules in a variable.
func Held(r *web.Request) *web.Response {
	var query struct {
		Owner string `json:"owner"`
		Limit int    `json:"limit"`
	}
	owner := rule.Field(&query.Owner, rule.Required)
	if err := r.QueryInto(&query, owner, rule.Field(&query.Limit, rule.Max(100))); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
