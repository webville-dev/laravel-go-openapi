package generator_test

import (
	"strings"
	"testing"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// Both packages are tagged Reports, and each package comment describes it.
var sharedTag = append(annotated[:2:2], get("/api/reports", "fixture/handlers/reports.Export"))

func TestConfigOrdersAndDescribesTheTags(t *testing.T) {
	cfg := generator.Config{Tags: []generator.Tag{
		{Name: "Reports", Description: "Everything the staff export."},
		{Name: "Events"},
	}}
	doc := documentOf(t, cfg, sharedTag...)

	equal(t, "the tags", doc.at("tags"), []map[string]string{
		{"name": "Reports", "description": "Everything the staff export."},
		{"name": "Events"},
		{"name": "Audit"},
	})
	if len(doc.warnings) > 0 {
		t.Errorf("the warnings are %v, want none", doc.warnings)
	}
}

func TestATagTwoPackagesDescribeIsAWarning(t *testing.T) {
	doc := documentOf(t, generator.Config{}, sharedTag...)

	equal(t, "the tags", doc.at("tags"), []map[string]string{
		{"name": "Audit"},
		{"name": "Events"},
		{"name": "Reports", "description": "Says with directives what its code can't."},
	})
	want := `the doc comments of fixture/handlers/annotated, fixture/handlers/reports all describe the tag "Reports"`
	if !strings.Contains(strings.Join(doc.warnings, "\n"), want) {
		t.Errorf("the warnings %v don't include %q", doc.warnings, want)
	}
}

func TestConfigNamingNoTagIsAWarning(t *testing.T) {
	cfg := generator.Config{Tags: []generator.Tag{{Name: "Billing"}, {Name: "Events"}, {Name: "Events"}}}
	doc := documentOf(t, cfg, annotated[:1]...)

	equal(t, "the tags", doc.at("tags"), []map[string]string{{"name": "Events"}, {"name": "Audit"}})
	equal(t, "the warnings", doc.warnings, []string{
		`-: Options.Tags lists "Billing", which no operation has: it is left out`,
		`-: Options.Tags lists "Events" twice: the first is used`,
	})
}
