package generator

import "testing"

func TestAHeaderDirectiveIsReadWordByWord(t *testing.T) {
	for args, want := range map[string]declaredHeader{
		`200 X-Total-Count`:                          {status: 200, name: "X-Total-Count"},
		`* X-Request-Cost float64`:                   {name: "X-Request-Cost", typ: "float64"},
		`429 Retry-After int "Seconds to wait."`:     {status: 429, name: "Retry-After", typ: "int", description: "Seconds to wait."},
		`200 X-Total "How many, in all."`:            {status: 200, name: "X-Total", description: "How many, in all."},
		"201\tETag  `The version's \"tag\".`":        {status: 201, name: "ETag", description: `The version's "tag".`},
		`200 X-Tier "app/plans".Tier`:                {status: 200, name: "X-Tier", typ: `"app/plans".Tier`},
		`200 X-Tier "app/plans".Tier "The plan."`:    {status: 200, name: "X-Tier", typ: `"app/plans".Tier`, description: "The plan."},
		`599 x.custom_header~1 time.Time "A  time."`: {status: 599, name: "x.custom_header~1", typ: "time.Time", description: "A  time."},
	} {
		g := &generator{warned: map[Warning]bool{}}
		got, ok := g.declaredHeader(&directive{name: "header", args: args})
		got.d = nil
		if !ok || got != want || len(g.diagnostics) > 0 {
			t.Errorf("//openapi:header %s is read as %+v, %v, with the problems %v, want %+v", args, got, ok, g.diagnostics, want)
		}
	}
}

func TestAHeaderDirectiveThatCantBeReadSaysWhy(t *testing.T) {
	for args, want := range map[string]string{
		`ok X-Total`:            `//openapi:header needs a status first, such as 200, or * for every response: "ok" isn't one`,
		`20 X-Total`:            `//openapi:header needs a status first, such as 200, or * for every response: "20" isn't one`,
		`600 X-Total`:           `//openapi:header needs a status first, such as 200, or * for every response: "600" isn't one`,
		`** X-Total`:            `//openapi:header needs a status first, such as 200, or * for every response: "**" isn't one`,
		`200`:                   `//openapi:header 200 needs the header's name after the status, such as X-Total-Count`,
		`200 "The total."`:      `//openapi:header 200 "The total." names the header "The total.", which isn't a header's name: a name is letters, digits and hyphens, such as X-Total-Count`,
		`200 X:Total`:           `//openapi:header 200 X:Total names the header X:Total, which isn't a header's name: a name is letters, digits and hyphens, such as X-Total-Count`,
		`200 content-type`:      `//openapi:header 200 content-type: Content-Type is the body's media type: give it in //openapi:response`,
		`200 X-Total The total`: `//openapi:header 200 X-Total The total has "The total" after the header's name: a type is one word, and a description is in quotes`,
		`200 X-Total int "a" b`: `//openapi:header 200 X-Total int "a" b has "int \"a\" b" after the header's name: a type is one word, and a description is in quotes`,
	} {
		g := &generator{warned: map[Warning]bool{}}
		_, ok := g.declaredHeader(&directive{name: "header", args: args})
		if ok || len(g.diagnostics) != 1 || g.diagnostics[0].warning.Message != want {
			t.Errorf("//openapi:header %s is read, %v, with the problems %v, want only %q", args, ok, g.diagnostics, want)
		}
	}
}
