package generator

import (
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"regexp/syntax"
	"strings"
	"testing"
)

var translations = []struct {
	name, source, want string
	// goOnly marks a translation that Go's regexp reads differently, which
	// is none of them: every translation must compile in both dialects.
	samples []string
}{
	{"case folding", `(?i)^[a-z0-9]+(?:-[a-z0-9]+)*$`, "^[0-9A-Za-zſ\u212a]+(?:-[0-9A-Za-zſ\u212a]+)*$", []string{"abc", "ABC", "a-B-9", "ſ", "\u212a", "a--b", "-a", "", "a b"}},
	{"a folded literal", `(?i)^straße|k$`, "^[Ssſ][Tt][Rr][Aa][\\xDFẞ][Ee]|[KkK]$", []string{"STRASSE", "straße", "STRAẞE", "ſtraße", "k", "K", "x"}},
	{"a flag that is switched off", `^(?i:ab)c$`, `^[Aa][Bb]c$`, []string{"abc", "ABc", "ABC"}},
	{"text anchors", `\A#(?P<hex>[0-9a-fA-F]{6})\z`, `^#(?:[0-9A-Fa-f]{6})$`, []string{"#00ff00", "#00FF00", "#00ff0", "#00ff00\n", "x#00ff00"}},
	{"an alternation in a group", `^(me|none|[1-9][0-9]*)$`, `^(?:me|none|[1-9][0-9]*)$`, []string{"me", "none", "12", "012", "", "men"}},
	{"Perl classes", `^\d+\s\w$`, `^[0-9]+[\t\n\f\r ][0-9A-Z_a-z]$`, []string{"12 a", "1 a", "1\va", "٣ a", "1\t_"}},
	{"a POSIX class", `^[[:alpha:]]+$`, `^[A-Za-z]+$`, []string{"abc", "é", "a1"}},
	{"a negated class", `^[^a-z]+?$`, `^[^a-z]+?$`, []string{"ABC", "aBC", "1\n2", "😀"}},
	{"dot", `^a.b$`, `^a[^\n]b$`, []string{"a\nb", "a\rb", "a b", "axb"}},
	{"dot that matches a line break", `(?s)^a.b$`, `^a[\s\S]b$`, []string{"a\nb", "axb", "ab"}},
	{"repeats", `^a{2,5}b{3}c{1,}(?U)d+$`, `^a{2,5}b{3}c{1,}d+?$`, []string{"aabbbcd", "abbbcd", "aaaaaabbbcd", "aabbbcdd"}},
	{"a literal that is syntax elsewhere", `^a-b\.c\{1\}/\[x\]$`, `^a-b\.c\{1\}\/\[x\]$`, []string{"a-b.c{1}/[x]", "a-bxc{1}/[x]"}},
	{"a class with syntax characters", `^[\]\[\-^\\]+$`, `^[\-\[-\^]+$`, []string{"[]", "-^\\", "a"}},
	{"an astral range", `^[\x{1F600}-\x{1F64F}]$`, `^[😀-🙏]$`, []string{"😀", "🙏", "🚀", "a"}},
	{"a Unicode category", `^\pL+$`, `^[\p{L}]+$`, []string{"abc", "éß", "日本", "a1", "𝒜"}},
	{"a negated Unicode category", `^\PL$`, `^[^\p{L}]$`, []string{"a", "1", "😀"}},
	{"categories and more", `^[\pL\pN_]+$`, `^[\p{L}\p{N}_]+$`, []string{"a1_", "é٣", "a-b"}},
	{"a word boundary", `\bgo\b`, `\bgo\b`, []string{"go", "let's go now", "gopher", "ago"}},
	{"nothing anchored", `ab+`, `ab+`, []string{"xabbx", "a", ""}},
	{"an empty alternative", `^(a|)$`, `^(?:a|(?:))$`, []string{"a", "", "b"}},
	{"a class of every character", `^0[\PN\pN]$`, `^0[\s\S]$`, []string{"0a", "01", "0\n", "0😀", "0", "a"}},
	{"a class of no character", `^a[^\s\S]?$`, `^a[^\s\S]?$`, []string{"a", "ab", "a\n", ""}},
}

func TestGoPatternsAreTranslatedForECMA262(t *testing.T) {
	for _, tc := range translations {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ecmaPattern(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("ecmaPattern(%s) = %s, want %s", tc.source, got, tc.want)
			}

			// A validator written in Go compiles the document's patterns
			// with Go's regexp, so the translation must mean the same there.
			source, translated := regexp.MustCompile(tc.source), regexp.MustCompile(got)
			for _, sample := range tc.samples {
				if source.MatchString(sample) != translated.MatchString(sample) {
					t.Errorf("%q matches %s: %v, but matches its translation %s: %v", sample, tc.source, source.MatchString(sample), got, translated.MatchString(sample))
				}
			}
		})
	}
}

// Node compiles each translation with the u flag, and must agree with Go
// on every sample.
func TestTranslationsMatchTheSameTextInNode(t *testing.T) {
	type check struct {
		Pattern string   `json:"pattern"`
		Samples []string `json:"samples"`
		Want    []bool   `json:"want"`
	}
	var checks []check
	for _, tc := range translations {
		got, err := ecmaPattern(tc.source)
		if err != nil {
			t.Fatal(err)
		}
		c := check{Pattern: got, Samples: tc.samples}
		for _, sample := range tc.samples {
			c.Want = append(c.Want, regexp.MustCompile(tc.source).MatchString(sample))
		}
		checks = append(checks, c)
	}

	const script = `
const checks = JSON.parse(require("fs").readFileSync(0, "utf8"))
let failed = false
for (const { pattern, samples, want } of checks) {
  let re
  try { re = new RegExp(pattern, "u") } catch (e) { console.log(pattern + " doesn't compile: " + e.message); failed = true; continue }
  samples.forEach((sample, i) => {
    if (re.test(sample) !== want[i]) { console.log(JSON.stringify(sample) + " matches " + pattern + ": " + re.test(sample) + ", want " + want[i]); failed = true }
  })
}
process.exit(failed ? 1 : 0)`
	input, _ := json.Marshal(checks)
	if out, err := node(t, script, string(input)); err != nil {
		t.Errorf("Node disagrees with Go:\n%s", out)
	}
}

func TestAPatternWithNoTranslationSaysWhy(t *testing.T) {
	for source, want := range map[string]string{
		`(?m)^a$`:        "(?m) anchors a line",
		`a(?=b)`:         "it isn't a pattern Go can parse",
		`a++`:            "it isn't a pattern Go can parse",
		`(a)\1`:          "it isn't a pattern Go can parse",
		`^\p{Greek}+$`:   "",
		`^[\p{Han}\pL]$`: "",
		`^(?:[\p{Lu}\p{Greek}\p{Cyrillic}\p{Han}\p{Arabic}\p{Hebrew}\p{Thai}\p{Hangul}\p{Devanagari}\p{Latin}]){1,3}\p{Sc}[^\p{Sm}\p{Common}]$`: "",
	} {
		got, err := ecmaPattern(source)
		switch {
		case want == "" && err != nil && !strings.Contains(err.Error(), "ranges"):
			t.Errorf("ecmaPattern(%s) failed: %v", source, err)
		case want == "" && err == nil:
			if _, compileErr := regexp.Compile(got); compileErr != nil {
				t.Errorf("ecmaPattern(%s) = %s, which Go can't compile: %v", source, got, compileErr)
			}
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("ecmaPattern(%s) = %s, %v, want an error that says %q", source, got, err, want)
		}
	}

	var scattered []rune
	for r := rune(0x4E00); len(scattered) < 2*(maxRanges+1); r += 2 {
		scattered = append(scattered, r, r)
	}
	if err := printClass(new(strings.Builder), scattered); err == nil || !strings.Contains(err.Error(), "ranges") {
		t.Errorf("a class of %d ranges is written out: %v", len(scattered)/2, err)
	}
	if _, err := ecmaPattern("^" + strings.Repeat("(?i:abcdefghij)", 60) + "$"); err == nil || !strings.Contains(err.Error(), "characters once translated") {
		t.Errorf("a translation of thousands of characters is written out: %v", err)
	}
}

// Whatever Go parses and the translator accepts, Go compiles once
// translated: a document's pattern never stops a validator written in Go.
func FuzzECMAPattern(f *testing.F) {
	for _, tc := range translations {
		f.Add(tc.source)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if _, err := syntax.Parse(source, syntax.Perl); err != nil {
			return
		}
		got, err := ecmaPattern(source)
		if err != nil {
			return
		}
		if _, err := regexp.Compile(got); err != nil {
			t.Errorf("ecmaPattern(%q) = %q, which Go can't compile: %v", source, got, err)
		}
	})
}

// node runs a script with Node, skipping the test where Node isn't
// installed.
func node(t *testing.T, script, input string) (string, error) {
	t.Helper()

	path, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node isn't installed, and the patterns must be checked in CI")
		}
		t.Skip("Node isn't installed")
	}
	cmd := exec.Command(path, "-e", script)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()

	return string(out), err
}
