// Package enums takes values from lists.
package enums

import (
	"os"
	"slices"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"fixture/models"
)

var (
	sizes    = []string{"s", "m", "l", "m"}
	colors   = [...]string{"red", "green"}
	shades   = append([]string{"light"}, "dark")
	both     = slices.Concat(sizes, colors[:0], shades)
	tiers    = []string{"free", "pro"}
	channels = []string{"email", os.Getenv("CHANNEL")}
	plans    = tiers
)

func init() {
	tiers[0] = "trial"
}

// Choices picks from lists.
type Choices struct {
	Size     string          `json:"size"`
	Color    string          `json:"color"`
	Shade    string          `json:"shade"`
	Both     string          `json:"both"`
	Status   models.Status   `json:"status"`
	Statuses []models.Status `json:"statuses"`
	Open     models.Status   `json:"open"`
	Local    string          `json:"local"`
	Mixed    string          `json:"mixed"`
	Not      string          `json:"not"`

	Tier    string `json:"tier"`
	Plan    string `json:"plan"`
	Channel string `json:"channel"`
	Region  string `json:"region"`
	Sort    string `json:"sort"`
	Shadow  string `json:"shadow"`

	// Stage is where the ticket stands.
	Stage  string   `json:"stage"`
	Stages []string `json:"stages"`
	Listed string   `json:"listed"`
	Phase  string   `json:"phase"`
	Step   string   `json:"step"`
}

func (f *Choices) Rules() validation.Rules {
	local := []string{"a", "b"}
	onlyOpen := []models.Status{models.Open}

	sorts := make([]string, 0, 2)
	for _, name := range local {
		sorts = append(sorts, name, "-"+name)
	}

	// A local that hides a package's list is the one the rule reads.
	sizes := []string{f.Size}

	return validation.For(f,
		rule.Field(&f.Size, rule.In(both[:3]...)),
		rule.Field(&f.Color, rule.In(colors[:]...)),
		rule.Field(&f.Shade, rule.In(shades...)),
		rule.Field(&f.Both, rule.In(both...)),
		rule.Field(&f.Status, rule.In(models.Statuses...)),
		rule.Field(&f.Statuses, rule.Each(rule.In(models.Statuses...))),
		rule.Field(&f.Open, rule.In(onlyOpen...)),
		rule.Field(&f.Local, rule.In(local...)),
		rule.Field(&f.Mixed, rule.In(append([]string{"x"}, local...)...)),
		rule.Field(&f.Not, rule.NotIn(local...)),

		rule.Field(&f.Tier, rule.In(tiers...)),
		rule.Field(&f.Plan, rule.In(plans...)),
		rule.Field(&f.Channel, rule.In(channels...)),
		rule.Field(&f.Region, rule.In(models.Regions...)),
		rule.Field(&f.Sort, rule.In(sorts...)),
		rule.Field(&f.Shadow, rule.In(sizes...)),

		// A string checked against every constant of a type is that type.
		rule.Field(&f.Stage, rule.Required, rule.In(models.Open, models.Closed)),
		rule.Field(&f.Stages, rule.Each(rule.In(models.Open, models.Closed))),
		rule.Field(&f.Listed, rule.In(models.Statuses...)),
		// The same values written out aren't the type's, and nor is a part
		// of them.
		rule.Field(&f.Phase, rule.In("open", "closed")),
		rule.Field(&f.Step, rule.In(models.Open)),
	)
}

// Store picks.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Choices]()
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(form)
}

// Listing is how a list is ordered and cut.
type Listing struct {
	Sort string `json:"sort"`
	Size int    `json:"size"`
	// Stage is the stage of the tickets to list.
	Stage string `json:"stage"`
}

func (f *Listing) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Stage, rule.In(models.Open, models.Closed)),
	)
}

// List reads its filters over their defaults.
func List(r *web.Request) *web.Response {
	filters := Listing{Sort: "newest", Size: 20, Stage: "open"}
	if err := r.QueryInto(&filters); err != nil {
		return web.Fail(err)
	}

	return web.JSON(filters)
}
