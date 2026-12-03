package generator

import (
	"slices"
	"testing"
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
