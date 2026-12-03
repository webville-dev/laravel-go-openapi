package generator

import (
	"go/ast"
	"go/doc"
	"strings"
	"unicode"
)

// docText returns a doc comment's text, without the comment markers or
// directives such as //go:generate.
func docText(group *ast.CommentGroup) string {
	if group == nil {
		return ""
	}

	return strings.TrimSpace(group.Text())
}

// summarize splits a doc comment into a summary, its first sentence, and a
// description, the rest. Go starts a doc comment with the name it
// documents, which reads oddly in API documentation, so "Index lists the
// published posts." becomes "Lists the published posts". A paragraph that
// starts with "Deprecated:" marks the operation deprecated.
func summarize(text, name string) (summary, description string, deprecated bool) {
	if text == "" {
		return "", "", false
	}

	var kept []string
	for _, paragraph := range strings.Split(text, "\n\n") {
		if strings.HasPrefix(paragraph, "Deprecated:") {
			deprecated = true
		}
		kept = append(kept, unwrap(paragraph))
	}

	summary = new(doc.Package).Synopsis(text)
	first := kept[0]
	if rest, ok := strings.CutPrefix(first, summary); ok {
		kept[0] = strings.TrimSpace(rest)
	} else {
		kept = kept[1:]
	}
	kept = slicesDeleteEmpty(kept)

	if rest, ok := strings.CutPrefix(summary, name+" "); ok {
		summary = rest
	}
	summary = strings.TrimSuffix(summary, ".")
	if summary != "" {
		runes := []rune(summary)
		runes[0] = unicode.ToUpper(runes[0])
		summary = string(runes)
	}

	return summary, strings.Join(kept, "\n\n"), deprecated
}

// unwrap joins the lines of a paragraph that gofmt wrapped. Indented
// lines, which are code, keep their breaks.
func unwrap(paragraph string) string {
	lines := strings.Split(paragraph, "\n")
	var out strings.Builder
	for i, line := range lines {
		if i > 0 {
			if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") || strings.HasPrefix(lines[i-1], "\t") {
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
		}
		out.WriteString(line)
	}

	return out.String()
}

// slicesDeleteEmpty returns the items that aren't empty, in order, so that
// joining the parts of a description leaves no gap where one is missing.
// It returns nil when none is left, and never changes items.
func slicesDeleteEmpty(items []string) []string {
	var kept []string
	for _, item := range items {
		if item != "" {
			kept = append(kept, item)
		}
	}

	return kept
}

// describe returns the description of a field, type, or constant from its
// doc comment. Go starts a doc comment with the name it documents, and
// often "is" after it, which API documentation reads better without: "Post
// is an article." becomes "An article.", and "Slug identifies the post."
// becomes "Identifies the post."
func describe(text, name string) string {
	if text == "" {
		return ""
	}
	text = strings.Join(slicesMap(strings.Split(text, "\n\n"), unwrap), "\n\n")
	rest, ok := strings.CutPrefix(text, name+" ")
	if !ok || rest == "" {
		return text
	}
	for _, verb := range []string{"is ", "are "} {
		if after, ok := strings.CutPrefix(rest, verb); ok && after != "" {
			rest = after
			break
		}
	}
	runes := []rune(rest)
	runes[0] = unicode.ToUpper(runes[0])

	return string(runes)
}

func slicesMap(items []string, fn func(string) string) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = fn(item)
	}

	return out
}

// snake returns a Go name in Laravel's rule spelling, so "AlphaNum" is
// "alpha_num" and "URLSchemes" is "url_schemes".
func snake(name string) string {
	switch name {
	case "IPv4", "IPv6":
		return strings.ToLower(name)
	}

	runes := []rune(name)
	var out strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) && i > 0 {
			afterLower := unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1])
			beforeLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if afterLower || beforeLower {
				out.WriteByte('_')
			}
		}
		out.WriteRune(unicode.ToLower(r))
	}

	return out.String()
}
