// Package annotated says with directives what its code can't.
//
//openapi:tag Reports
package annotated

import (
	"encoding/json"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Event is something that happened to an order.
//
//openapi:description One entry of the audit trail.
type Event struct {
	ID int64 `json:"id"`
	// Kind says which type Payload holds.
	Kind string `json:"kind"`
	// Payload is what happened, or null once it has been purged.
	//
	//openapi:type kind: order=OrderPayload | refund=RefundPayload | nil
	Payload any `json:"payload"`
	// Changes are the fields that changed.
	//
	//openapi:freeform
	//openapi:description The fields that changed, by name.
	//openapi:example {"status": "paid"}
	Changes map[string]any `json:"changes"`
	//openapi:type Note | Link | nil
	Attachment any `json:"attachment"`
	//openapi:type "fixture/models".User
	Actor any `json:"actor"`
	//openapi:type "low" | "high"
	//openapi:example high
	//openapi:example "low"
	Level string `json:"level"`
	//openapi:deprecated Use level.
	Priority int  `json:"priority"`
	Meta     Meta `json:"meta"`
	Source   Source
	// Deprecated: Use id.
	Legacy string `json:"legacy"`
}

type OrderPayload struct {
	Total int `json:"total"`
}

type RefundPayload struct {
	Reason string `json:"reason"`
}

type Note struct {
	Text string `json:"text"`
}

type Link struct {
	URL string `json:"url"`
}

// Meta writes its own JSON.
//
//openapi:type map[string]string
type Meta struct{ values map[string]string }

func (m Meta) MarshalJSON() ([]byte, error) { return json.Marshal(m.values) }

// Source is where an event came from.
//
//openapi:freeform
//openapi:example "webhook"
type Source interface{ source() }

// load reads the events from wherever they are kept.
var load func(r *web.Request) (any, error)

// Index lists the events of an order.
//
// The doc comment's own description.
//
//openapi:summary List the events
//openapi:description Newest first.
//openapi:description
//openapi:description Staff see every tenant's.
//openapi:tag Events
//openapi:tag Audit
//openapi:response 200 []Event "The events."
//openapi:response 402 "The plan doesn't include the audit trail."
//openapi:response 409 @empty
//openapi:response 503 text/plain "The trail is being rebuilt."
func Index(r *web.Request) *web.Response {
	events, err := load(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(events)
}

// Show shows an event.
//
//openapi:deprecated Use the list.
//openapi:response 404 @error "No such event."
func Show(r *web.Request) *web.Response {
	return web.JSON(Event{})
}

// Internal is for the support team's tools.
//
//openapi:hide
func Internal(r *web.Request) *web.Response {
	return web.JSON(Event{})
}

// Filters narrows the list.
type Filters struct {
	//openapi:type "at" | "-at"
	Sort string `json:"sort"`
	//openapi:type "order" | "refund"
	Kinds []string `json:"kinds"`
}

func (f *Filters) Rules() validation.Rules {
	sorts := []string{}
	for _, name := range []string{"at"} {
		sorts = append(sorts, name, "-"+name)
	}

	return validation.For(f,
		rule.Field(&f.Sort, rule.In(sorts...)),
	)
}

// Search finds events.
func Search(r *web.Request) *web.Response {
	if _, err := r.Query[Filters](); err != nil {
		return web.Fail(err)
	}

	return web.JSON([]Event{})
}
