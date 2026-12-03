package generator

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func TestAUnionSplitsAtTheBarsOutsideStringsAndBrackets(t *testing.T) {
	for args, want := range map[string][]string{
		`A | B | nil`:                 {"A", "B", "nil"},
		`"a|b" | "c"`:                 {`"a|b"`, `"c"`},
		`a="x\"|y" | b=B`:             {`a="x\"|y"`, `b=B`},
		`"x\\" | "y"`:                 {`"x\\"`, `"y"`},
		"`x\\` | `y|z`":               {"`x\\`", "`y|z`"},
		`[]A | map[string]func(B|C)D`: {"[]A", "map[string]func(B|C)D"},
		`A || B`:                      {"A", "", "B"},
	} {
		if got := splitMembers(args); !slices.Equal(got, want) {
			t.Errorf("splitMembers(%s) = %q, want %q", args, got, want)
		}
	}
}

// A union comes apart at its bars and at nothing else: the members joined
// by bars are the union again, but for the space around them, and a bar in
// a string or in brackets stays in its member.
func FuzzSplitMembers(f *testing.F) {
	for _, seed := range []string{`A | B | nil`, `a="x\"|y" | b=B`, "`x\\` | `y|z`", `map[string]func(B|C)D`, `"open | A`, `A] | B`} {
		f.Add(seed)
	}
	spaceless := func(text string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}

			return r
		}, text)
	}
	f.Fuzz(func(t *testing.T, args string) {
		if joined := strings.Join(splitMembers(args), "|"); spaceless(joined) != spaceless(args) {
			t.Errorf("splitMembers(%q) joins to %q", args, joined)
		}

		quoted := strconv.Quote(args)
		members := []string{quoted, "tag=" + quoted, "[" + quoted + "]", "func(" + quoted + ")"}
		if !strings.Contains(args, "`") {
			members = append(members, "`"+args+"`")
		}
		union := strings.Join(members, " | ")
		if got := splitMembers(union); !slices.Equal(got, members) {
			t.Errorf("splitMembers(%q) = %q, want %q", union, got, members)
		}
	})
}
