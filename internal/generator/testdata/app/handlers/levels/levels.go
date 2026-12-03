// Package levels says how much a member may do.
package levels

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Level is how much a member may do.
type Level int

const (
	LevelGuest Level = iota
	LevelMember
	LevelAdmin
	// LevelDefault is what a new member gets.
	LevelDefault = LevelGuest
)

// Tier is a plan, by its number.
type Tier int

const (
	Tier1 Tier = 1
	Tier2 Tier = 2
)

// Grade is a member's standing.
type Grade string

const (
	GradeGood Grade = "good"
	GradePoor Grade = "poor"
)

// Member is someone in a team.
type Member struct {
	Level Level `json:"level"`
	Tier  Tier  `json:"tier"`
	Grade Grade `json:"grade"`
}

// Show answers with a member.
func Show(r *web.Request) *web.Response {
	return web.JSON(Member{})
}

// Promote raises a member's level.
type Promote struct {
	Level Level `json:"level"`
}

func (f *Promote) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Level, rule.Required, rule.In(LevelMember, LevelAdmin)),
	)
}

// Update raises a member's level.
func Update(r *web.Request) *web.Response {
	if _, err := r.Validate[Promote](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
