package tickets

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"fixture/models"
	"fixture/rules"
)

// Filters narrows the list of tickets.
type Filters struct {
	// Team is the team whose tickets to list.
	Team string `json:"team"`
	// Status keeps the tickets in this status.
	Status models.Status `json:"status"`
	// Priorities keeps the tickets of these priorities.
	Priorities []models.Priority `json:"priorities"`
	// Created keeps the tickets created in this range.
	Created Range `json:"created"`
	// Limit is how many tickets to list.
	Limit int `json:"limit"`
	// Search keeps the tickets whose subject holds this text.
	Search string `json:"search"`
	// MinPriority keeps the tickets of at least this priority.
	MinPriority *int64 `json:"min_priority"`
	// Except leaves out the tickets in this status.
	Except *models.Status `json:"except"`
}

// Range is a span of days.
type Range struct {
	From *date.Date `json:"from"`
	To   *date.Date `json:"to"`
}

func (f *Filters) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Team, rule.Required, rule.Max(40)),
		rule.Field(&f.Limit, rule.Between(1, 100)),
	)
}

// Address is where to send an engineer.
type Address struct {
	Street  string `json:"street"`
	Country string `json:"country"`
}

func (a *Address) Rules() validation.Rules {
	return validation.For(a,
		rule.Field(&a.Street, rule.Required, rule.Max(255)),
		rule.Field(&a.Country, rule.Required, rule.Size(2)),
	)
}

// Contact is embedded in the forms that say who to answer.
type Contact struct {
	// Email is where the answer goes.
	Email string `json:"email"`
	// Website is the customer's site.
	Website *string `json:"website"`
}

func (c *Contact) Rules() validation.Rules {
	return validation.For(c,
		rule.Field(&c.Email, rule.Required, rule.Email, rule.Unique("users", "email")),
		rule.Field(&c.Website, rule.URL),
	)
}

// StoreTicket opens a ticket.
type StoreTicket struct {
	Contact

	// Subject says what is wrong in a line.
	Subject string `json:"subject"`
	// Reference is the customer's own code for the ticket.
	Reference string            `json:"reference"`
	Priority  models.Priority   `json:"priority"`
	Quantity  int               `json:"quantity"`
	Discount  *float64          `json:"discount"`
	Scores    []int             `json:"scores"`
	Labels    map[string]string `json:"labels"`
	// Password protects the ticket. It is never trimmed.
	Password string          `json:"password"`
	Code     string          `json:"code"`
	Nickname string          `json:"nickname"`
	Notify   bool            `json:"notify"`
	Address  Address         `json:"address"`
	Billing  *Address        `json:"billing"`
	DueOn    date.Date       `json:"due_on"`
	Budget   numeric.Decimal `json:"budget"`
	Assignee int64           `json:"assignee_id"`
	Notes    string          `json:"notes"`
	Skipped  string          `json:"-"`
}

func (f *StoreTicket) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Subject, rule.Required, rule.Min(5), rule.Message(rule.Max(120), "Keep it short.")).Label("summary"),
		rule.Field(&f.Reference, rule.UUID, rule.StartsWith("a", "b")),
		rule.Field(&f.Priority, rule.Required, rule.In(models.Low, models.High)),
		rule.Field(&f.Quantity, rule.Required, rule.Between(1, 99)),
		rule.Field(&f.Discount, rule.Min(0), rule.Max(0.5), rule.MultipleOf(0.05)),
		rule.Field(&f.Scores, rule.Required, rule.Max(10), rule.Each(rule.Between(1, 5))),
		rule.Field(&f.Labels, rule.Max(3), rule.Each(rule.Max(20))),
		rule.Field(&f.Password, rule.Required, rule.Password.Min(12).Letters(), rule.Max(72)),
		rule.Field(&f.Code, rule.Size(6), rule.Regex(`^[A-Z0-9]+$`), rule.NotIn("AAAAAA", "000000")),
		rule.Field(&f.Nickname,
			rule.When(f.Notify, rule.Required, rule.Min(2)),
			rules.Slug{},
			rules.NoProfanity,
			rules.Longer(3),
			rule.Func(func(ctx context.Context, field validation.Field) error { return nil }),
		),
		rule.Field(&f.Assignee, model.Exists[models.User]()),
		rule.Field(&f.Notes, rule.Min(10)),
	)
}

// Authorize lets only the support team open tickets.
func (f *StoreTicket) Authorize(r *web.Request) error { return nil }

// UpdateTicket changes the fields a request sends.
type UpdateTicket struct {
	Subject  validation.Sometimes[string]          `json:"subject"`
	Status   validation.Sometimes[models.Status]   `json:"status"`
	DueOn    validation.Sometimes[*date.Date]      `json:"due_on"`
	Priority validation.Sometimes[models.Priority] `json:"priority"`
}

func (f *UpdateTicket) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Subject, rule.Required, rule.Max(120)),
		rule.Field(&f.Status, rule.Required),
	)
}

// Dynamic has rules that depend on the request.
type Dynamic struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size string `json:"size"`
}

func (f *Dynamic) Rules(r *web.Request) (validation.Rules, error) {
	name := []validation.Rule{rule.Required}
	if r.Method == "PUT" {
		name = append(name, rule.Max(10))
	}
	limit := len(r.Method)
	kind := rule.Max(3)

	return validation.For(f,
		rule.Field(&f.Name, name...),
		rule.Field(&f.Kind, kind),
		rule.Field(&f.Size, rule.Max(limit)),
	), nil
}
