package generator

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// The pattern must accept exactly the text that Laravel accepts: it trims
// the text, skips a blank optional field, and then counts characters.
func TestTrimmedLengthMatchesWhatLaravelAccepts(t *testing.T) {
	texts := []string{
		"", " ", "\t\n", "a", " a ", "ab", " ab ", "a b", "  a b  ", "abc", "\tabc\n", "abcd", " abcd ", "abcde",
		"a\nb", "a  b", "é", " éé ", "日本語", " ab ", "\u0085abc", "abcdef", "  abcdef  ", "a    f",
		strings.Repeat("x", 9), " " + strings.Repeat("x", 10) + " ", strings.Repeat("x", 11),
	}

	for _, limits := range [][2]int{{0, 0}, {0, 1}, {0, 3}, {0, 10}, {1, -1}, {1, 1}, {1, 2}, {1, 4}, {2, -1}, {2, 2}, {2, 5}, {3, 3}, {5, 10}, {6, 6}} {
		lo, hi := limits[0], limits[1]
		for _, blank := range []bool{false, true} {
			pattern, ok := trimmedLength(lo, hi, blank)
			if !ok {
				t.Fatalf("no pattern for %d to %d", lo, hi)
			}
			compiled := regexp.MustCompile(pattern)

			for _, text := range texts {
				trimmed := strings.TrimSpace(text)
				length := utf8.RuneCountInString(trimmed)
				want := length >= lo && (hi < 0 || length <= hi)
				if blank && trimmed == "" {
					want = true
				}
				if got := compiled.MatchString(text); got != want {
					t.Errorf("%d to %d, blank allowed %v: %q matches %v, want %v (pattern %s)", lo, hi, blank, text, got, want, pattern)
				}
			}
		}
	}
}

func TestALimitTooLongForAPatternHasNone(t *testing.T) {
	if pattern, ok := trimmedLength(0, 20000, true); ok {
		t.Errorf("a limit of 20000 characters has the pattern %s, which Go's regular expressions can't compile", pattern)
	}
	if pattern, ok := trimmedLength(0, 1000, true); !ok || regexp.MustCompile(pattern) == nil {
		t.Error("a limit of 1000 characters has no pattern")
	}
}

func TestSummariesReadAsDocumentation(t *testing.T) {
	summary, description, deprecated := summarize("Index lists the published posts, newest\nfirst.\n\nDrafts are left out.\n\nDeprecated: use Search.", "Index")
	if summary != "Lists the published posts, newest first" {
		t.Errorf("summary is %q", summary)
	}
	if description != "Drafts are left out.\n\nDeprecated: use Search." {
		t.Errorf("description is %q", description)
	}
	if !deprecated {
		t.Error("the operation isn't deprecated")
	}

	for text, want := range map[string]string{
		"Post is an article.":       "An article.",
		"Tags are the topics.":      "The topics.",
		"Slug identifies the post.": "Identifies the post.",
		"The headline.":             "The headline.",
	} {
		name, _, _ := strings.Cut(text, " ")
		if got := describe(text, name); text != "The headline." && got != want {
			t.Errorf("describe(%q) = %q, want %q", text, got, want)
		}
	}
	if got := describe("The headline.", "Title"); got != "The headline." {
		t.Errorf("a comment that doesn't start with the name became %q", got)
	}
}

func TestRuleNamesAreSpelledAsLaravelSpellsThem(t *testing.T) {
	for name, want := range map[string]string{
		"AlphaNum": "alpha_num", "URLSchemes": "url_schemes", "MACAddress": "mac_address", "IPv4": "ipv4",
		"StartsWith": "starts_with", "GTE": "gte", "UUID": "uuid", "HexColor": "hex_color", "DoesntEndWith": "doesnt_end_with",
	} {
		if got := snake(name); got != want {
			t.Errorf("snake(%q) = %q, want %q", name, got, want)
		}
	}
}
