package generator

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

func TestEnumNamesLeaveOffTheTypesName(t *testing.T) {
	for _, test := range []struct {
		typeName string
		names    []string
		want     []string
	}{
		{"Priority", []string{"PriorityNone", "PriorityLow"}, []string{"None", "Low"}},
		{"Priority", []string{"Priority_None", "Priority_Low"}, []string{"None", "Low"}},
		// Constants named without the type are already as short as they get.
		{"Priority", []string{"Low", "High"}, []string{"Low", "High"}},
		// What is left must be a name of its own: not empty, not led by a
		// digit, and not the end of a longer word.
		{"Tier", []string{"Tier1", "Tier2"}, []string{"Tier1", "Tier2"}},
		{"Stat", []string{"Status", "StatOpen"}, []string{"Status", "Open"}},
		{"Mode", []string{"Mode", "ModeOff"}, []string{"Mode", "Off"}},
		// Two constants can't share a name, so all are kept whole.
		{"Mode", []string{"ModeOff", "Off"}, []string{"ModeOff", "Off"}},
	} {
		if got := enumNames(test.typeName, test.names); !slices.Equal(got, test.want) {
			t.Errorf("the constants %v of %s are named %v, want %v", test.names, test.typeName, got, test.want)
		}
	}
}

func TestAPackagesNameIsCasedAsATypes(t *testing.T) {
	for name, want := range map[string]string{
		"teammembers": "Teammembers", "team_members": "TeamMembers", "v2": "V2", "admin/members": "AdminMembers",
	} {
		if got := pascal(name); got != want {
			t.Errorf("%s is cased as %s, want %s", name, got, want)
		}
	}
}

// The patterns written for Laravel's named rules must accept what the
// rules accept: as Go reads their source, as Go reads the translation in
// the document, and as Node reads it with the u flag.
func TestNamedRulesMatchLaravels(t *testing.T) {
	rules := map[string]rule.Check{
		"ULID": rule.ULID, "HexColor": rule.HexColor, "Alpha": rule.Alpha, "AlphaNum": rule.AlphaNum,
		"AlphaDash": rule.AlphaDash, "ASCII": rule.ASCII,
	}
	samples := []string{
		"", " ", "a", "abc", "ABC", "a b", " abc", "abc\n", "a1", "a_b", "a-b", "a.b", "é", "é", "日本語", "٣", "ⅷ", "a😀", "\x00\x7f", "\u0080",
		"#fff", "#FFFF", "#1e90ff", "#1E90FF80", "#fffff", "#ggg", "fff", "#fff\n", "#fff\n\n", "#ſff",
		"01ARZ3NDEKTSV4RRFFQ69G5FAV", "01arz3ndektsv4rrffq69g5fav", "81ARZ3NDEKTSV4RRFFQ69G5FAV", "01ARZ3NDEKTSV4RRFFQ69G5FAI", "01ARZ3NDEKTSV4RRFFQ69G5FA",
	}
	if len(rules) != len(namedPatterns) {
		t.Fatalf("%d of the %d named patterns are checked", len(rules), len(namedPatterns))
	}

	type check struct {
		Pattern string   `json:"pattern"`
		Samples []string `json:"samples"`
		Want    []bool   `json:"want"`
	}
	var checks []check
	for name, laravel := range rules {
		source := regexp.MustCompile(namedPatterns[name])
		translation, err := ecmaPattern(namedPatterns[name])
		if err != nil {
			t.Fatalf("%s has no translation: %v", name, err)
		}
		translated := regexp.MustCompile(translation)

		c := check{Pattern: translation, Samples: samples}
		for _, sample := range samples {
			want := laravel.Validate(t.Context(), validation.Field{Value: sample, Present: true}) == nil
			if got := source.MatchString(sample); got != want {
				t.Errorf("%s matches %q: %v, and Laravel's rule passes it: %v", name, sample, got, want)
			}
			if got := translated.MatchString(sample); got != want {
				t.Errorf("%s's translation %s matches %q: %v, and Laravel's rule passes it: %v", name, translation, sample, got, want)
			}
			c.Want = append(c.Want, want)
		}
		checks = append(checks, c)
	}

	const script = `
const checks = JSON.parse(require("fs").readFileSync(0, "utf8"))
let failed = false
for (const { pattern, samples, want } of checks) {
  const re = new RegExp(pattern, "u")
  samples.forEach((sample, i) => {
    if (re.test(sample) !== want[i]) { console.log(JSON.stringify(sample) + " matches " + pattern + ": " + re.test(sample) + ", want " + want[i]); failed = true }
  })
}
process.exit(failed ? 1 : 0)`
	input, _ := json.Marshal(checks)
	if out, err := node(t, script, string(input)); err != nil {
		t.Errorf("Node disagrees with Laravel:\n%s", out)
	}
}
