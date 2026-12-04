package misuse

import "go.laravel.com/web"

// Orphan is on no route.
//
//openapi:response 200 Nope
//openapi:response 201 models.User
//openapi:response 202 "fixture/nowhere".User
//openapi:response 204 Other
//openapi:response 302 @error
//openapi:response 203 Quiet
//openapi:response 404
//openapi:response 503 text/plain
func Orphan(r *web.Request) *web.Response {
	return web.NoContent()
}

// Secret is on a route, and hidden.
//
//openapi:hide
//openapi:response 200 Nope
//openapi:response 201 models.User
//openapi:response 202 "fixture/nowhere".User
//openapi:response 204 Other
//openapi:response 302 @error
func Secret(r *web.Request) *web.Response {
	return web.NoContent()
}

// Quiet is named by Orphan's directive alone.
type Quiet struct {
	ID int `json:"id"`
}

// Spare is in no request and no response.
type Spare struct {
	//openapi:type Nope
	Unknown any `json:"unknown"`
	//openapi:type kind: a=Nope | b=Other
	Chosen any `json:"chosen"`
	//openapi:type "a" | Other
	Mixed any `json:"mixed"`
	//openapi:type Other |
	Trailing any `json:"trailing"`
	//openapi:type Other | nil
	Fine any `json:"fine"`
	//openapi:type "low" | "high"
	Level string `json:"level"`
	// Reported as having both, and not for the type it names.
	//
	//openapi:freeform
	//openapi:type Nope
	Both  any `json:"both"`
	Inner struct {
		//openapi:type Nope
		Deep any `json:"deep"`
	} `json:"inner"`
}

// Loose is in no request and no response.
//
//openapi:type Nope | Other
type Loose any

// Retired shows a retired thing.
//
// Deprecated: Use Orphan.
//
//openapi:summary Shows a retired thing
//openapi:deprecated
func Retired(r *web.Request) *web.Response {
	return web.NoContent()
}
