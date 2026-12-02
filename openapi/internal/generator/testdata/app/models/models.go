// Package models is the fixture's data.
package models

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/numeric"
)

// Priority ranks a ticket.
type Priority int

const (
	// Low is for a ticket that can wait.
	Low Priority = 1
	// Normal is for most tickets.
	Normal Priority = 2
	// High is for a ticket that can't wait.
	High Priority = 3
)

// Status is whether a ticket still needs work.
type Status string

const (
	Open   Status = "open"
	Closed Status = "closed"
)

// Timestamps are when a row was created and last changed.
type Timestamps struct {
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Ticket is a request for help.
type Ticket struct {
	ID int64 `json:"id"`
	// Reference is the code that customers quote, such as "TCK-1042".
	Reference string   `json:"reference"`
	Subject   string   `json:"subject"`
	Priority  Priority `json:"priority"`
	Status    Status   `json:"status"`
	// Total is what the work cost.
	Total numeric.Decimal `json:"total"`
	// DueOn is the day the ticket should be closed by.
	DueOn *date.Date `json:"due_on"`
	// Meta is whatever the integration that opened the ticket sent.
	Meta     map[string]any `json:"meta"`
	Internal string         `json:"-"`
	Timestamps

	Assignee *User `json:"assignee,omitzero" model:"belongs_to"`
}

// RouteKeyName finds tickets in URLs by their reference.
func (Ticket) RouteKeyName() string { return "reference" }

// User is a member of the support team.
type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

// Statuses are the statuses a ticket can be given.
var Statuses = []Status{Open, Closed}

// Regions are where a ticket can be handled. Another package adds to them.
var Regions = []string{"eu", "us"}
