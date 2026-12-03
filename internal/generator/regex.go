package generator

import (
	"cmp"
	"errors"
	"fmt"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
)

const (
	// maxPattern is the longest pattern the document holds.
	maxPattern = 2000
	// maxRanges is the most ranges a character class is written with.
	maxRanges = 256
	// tableRanges is how many ranges a class has before the Unicode
	// categories it holds are written by name, as \p{L}.
	tableRanges = 32
)

// ecmaPattern translates a Go regular expression into one that ECMA-262
// reads the same way with the u flag, which is the dialect JSON Schema asks
// for. Go's own syntax differs: (?i) and the other flags, \A and \z, named
// groups as (?P<name>...), and classes such as \d and \s that match
// different characters.
//
// The pattern is parsed as Go parses it and printed from the parse tree, so
// flags, anchors, and classes are already resolved. The output also stays
// within what Go's regexp reads, since validators written in Go compile a
// document's patterns with it.
func ecmaPattern(pattern string) (string, error) {
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", errors.New("it isn't a pattern Go can parse")
	}

	var out strings.Builder
	if err := printRegexp(&out, tree); err != nil {
		return "", err
	}
	if out.Len() > maxPattern {
		return "", fmt.Errorf("it is %d characters once translated", out.Len())
	}

	return out.String(), nil
}

// printRegexp writes the parse tree re in syntax that both dialects read
// alike. The parser has resolved the flags by now, so none is written:
// (?i) is spelled out as a class of each letter's cases, and (?s) decides
// which of the two any-character operators a dot is. A dot is never
// written as one, since the dialects disagree on the line breaks it
// matches. Every group is written as (?:...), since a pattern in a schema
// has nothing to refer back to a capture with.
//
// It returns an error for what has no translation: a (?m) line anchor, a
// class of more ranges than maxRanges, or an operator this function
// doesn't know. The error completes a sentence that starts with the
// pattern, as "it uses ...". out may hold a part of the pattern when it
// does.
func printRegexp(out *strings.Builder, re *syntax.Regexp) error {
	switch re.Op {
	case syntax.OpNoMatch:
		out.WriteString(`[^\s\S]`)
	case syntax.OpEmptyMatch:
		out.WriteString(`(?:)`)

	case syntax.OpLiteral:
		for _, r := range re.Rune {
			orbit := []rune{r}
			if re.Flags&syntax.FoldCase != 0 {
				// Go folds k to the Kelvin sign and s to the long s, and
				// the application accepts them, so the document does too.
				for folded := unicode.SimpleFold(r); folded != r; folded = unicode.SimpleFold(folded) {
					orbit = append(orbit, folded)
				}
			}
			if len(orbit) == 1 {
				printLiteral(out, r)
				continue
			}
			slices.Sort(orbit)
			out.WriteByte('[')
			for _, r := range orbit {
				printClassRune(out, r)
			}
			out.WriteByte(']')
		}

	case syntax.OpCharClass:
		return printClass(out, re.Rune)
	case syntax.OpAnyCharNotNL:
		// ECMA-262's dot leaves out \r, U+2028, and U+2029 too.
		out.WriteString(`[^\n]`)
	case syntax.OpAnyChar:
		out.WriteString(`[\s\S]`)

	case syntax.OpBeginText:
		out.WriteString(`^`)
	case syntax.OpEndText:
		out.WriteString(`$`)
	case syntax.OpBeginLine, syntax.OpEndLine:
		return errors.New("(?m) anchors a line, which the two dialects can't both say")
	case syntax.OpWordBoundary:
		out.WriteString(`\b`)
	case syntax.OpNoWordBoundary:
		out.WriteString(`\B`)

	case syntax.OpCapture:
		// Nothing can refer back to a group, so a group that captures
		// matches what one that doesn't matches.
		out.WriteString(`(?:`)
		if err := printRegexp(out, re.Sub[0]); err != nil {
			return err
		}
		out.WriteString(`)`)

	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		sub := re.Sub[0]
		atom := sub.Op == syntax.OpCharClass || sub.Op == syntax.OpCapture || sub.Op == syntax.OpAnyChar ||
			sub.Op == syntax.OpAnyCharNotNL || (sub.Op == syntax.OpLiteral && len(sub.Rune) == 1)
		if !atom {
			out.WriteString(`(?:`)
		}
		if err := printRegexp(out, sub); err != nil {
			return err
		}
		if !atom {
			out.WriteString(`)`)
		}

		switch {
		case re.Op == syntax.OpStar:
			out.WriteByte('*')
		case re.Op == syntax.OpPlus:
			out.WriteByte('+')
		case re.Op == syntax.OpQuest:
			out.WriteByte('?')
		case re.Max == re.Min:
			fmt.Fprintf(out, "{%d}", re.Min)
		case re.Max < 0:
			fmt.Fprintf(out, "{%d,}", re.Min)
		default:
			fmt.Fprintf(out, "{%d,%d}", re.Min, re.Max)
		}
		if re.Flags&syntax.NonGreedy != 0 {
			out.WriteByte('?')
		}

	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if sub.Op != syntax.OpAlternate {
				if err := printRegexp(out, sub); err != nil {
					return err
				}

				continue
			}
			out.WriteString(`(?:`)
			if err := printRegexp(out, sub); err != nil {
				return err
			}
			out.WriteString(`)`)
		}

	case syntax.OpAlternate:
		for i, sub := range re.Sub {
			if i > 0 {
				out.WriteByte('|')
			}
			if err := printRegexp(out, sub); err != nil {
				return err
			}
		}

	default:
		return fmt.Errorf("it uses %s, which has no translation", re.Op)
	}

	return nil
}

// printClass writes a character class from its ranges, as pairs of first
// and last runes. A class that is most of Unicode is written as what it
// leaves out, so [^a-z] stays [^a-z].
func printClass(out *strings.Builder, ranges []rune) error {
	negated := false
	if len(ranges) >= 2 && ranges[0] == 0 && ranges[len(ranges)-1] == unicode.MaxRune {
		var gaps []rune
		for i := 1; i+1 < len(ranges); i += 2 {
			gaps = append(gaps, ranges[i]+1, ranges[i+1]-1)
		}
		ranges, negated = gaps, true
	}
	// A class of every character has no gaps, and one of no character has
	// no ranges. ECMA-262 reads [^] and [] as those, and Go reads neither.
	if len(ranges) == 0 {
		if negated {
			out.WriteString(`[\s\S]`)
		} else {
			out.WriteString(`[^\s\S]`)
		}

		return nil
	}

	var tables []string
	if len(ranges)/2 > tableRanges {
		ranges, tables = categoriesIn(ranges)
	}
	if len(ranges)/2 > maxRanges {
		return fmt.Errorf("a character class in it has %d ranges", len(ranges)/2)
	}

	out.WriteByte('[')
	if negated {
		out.WriteByte('^')
	}
	for _, table := range tables {
		fmt.Fprintf(out, `\p{%s}`, table)
	}
	for i := 0; i < len(ranges); i += 2 {
		printClassRune(out, ranges[i])
		if ranges[i+1] == ranges[i] {
			continue
		}
		if ranges[i+1] != ranges[i]+1 {
			out.WriteByte('-')
		}
		printClassRune(out, ranges[i+1])
	}
	out.WriteByte(']')

	return nil
}

// categoriesIn takes out of ranges every Unicode general category that the
// ranges hold all of, largest first, so \pL is written as \p{L} and not as
// its 650 ranges. Both dialects name the categories alike. They name
// scripts differently, so a script stays ranges.
func categoriesIn(ranges []rune) (rest []rune, names []string) {
	type category struct {
		name   string
		ranges []rune
		size   int
	}
	var categories []category
	for name, table := range unicode.Categories {
		c := category{name: name, ranges: tableRanges16And32(table)}
		for i := 0; i < len(c.ranges); i += 2 {
			c.size += int(c.ranges[i+1]-c.ranges[i]) + 1
		}
		categories = append(categories, c)
	}
	slices.SortFunc(categories, func(a, b category) int {
		return cmp.Or(cmp.Compare(b.size, a.size), cmp.Compare(a.name, b.name))
	})

	rest = ranges
	for _, c := range categories {
		if c.size == 0 || !holds(rest, c.ranges) {
			continue
		}
		rest = without(rest, c.ranges)
		names = append(names, c.name)
	}

	return rest, names
}

// tableRanges16And32 returns a Unicode table as pairs of first and last
// runes, in order.
func tableRanges16And32(table *unicode.RangeTable) []rune {
	var out []rune
	add := func(lo, hi, stride rune) {
		if stride == 1 {
			out = append(out, lo, hi)
			return
		}
		for r := lo; r <= hi; r += stride {
			out = append(out, r, r)
		}
	}
	for _, r := range table.R16 {
		add(rune(r.Lo), rune(r.Hi), rune(r.Stride))
	}
	for _, r := range table.R32 {
		add(rune(r.Lo), rune(r.Hi), rune(r.Stride))
	}

	return out
}

// holds reports whether every rune of part is in ranges.
func holds(ranges, part []rune) bool {
	i := 0
	for j := 0; j < len(part); j += 2 {
		for i < len(ranges) && ranges[i+1] < part[j] {
			i += 2
		}
		if i >= len(ranges) || ranges[i] > part[j] || ranges[i+1] < part[j+1] {
			return false
		}
	}

	return true
}

// without returns ranges with the runes of part taken out. Every rune of
// part is in ranges.
func without(ranges, part []rune) []rune {
	var out []rune
	j := 0
	for i := 0; i < len(ranges); i += 2 {
		lo, hi := ranges[i], ranges[i+1]
		for j < len(part) && part[j+1] < lo {
			j += 2
		}
		for j < len(part) && part[j] <= hi {
			if part[j] > lo {
				out = append(out, lo, part[j]-1)
			}
			lo = part[j+1] + 1
			j += 2
		}
		if lo <= hi {
			out = append(out, lo, hi)
		}
	}

	return out
}

// printLiteral writes a rune that stands for itself. With the u flag,
// ECMA-262 lets a backslash go before a syntax character and nothing else,
// so a hyphen is written bare.
func printLiteral(out *strings.Builder, r rune) {
	if strings.ContainsRune(`\.+*?()|[]{}^$/`, r) {
		out.WriteByte('\\')
		out.WriteRune(r)

		return
	}
	printRune(out, r)
}

// printClassRune writes a rune inside a character class.
func printClassRune(out *strings.Builder, r rune) {
	if strings.ContainsRune(`\]^-[`, r) {
		out.WriteByte('\\')
		out.WriteRune(r)

		return
	}
	printRune(out, r)
}

// printRune writes a rune in a form both dialects read: \xHH for a control
// character or a Latin-1 one, and the rune itself otherwise. Go has no
// \uXXXX and ECMA-262 has no \x{...}.
func printRune(out *strings.Builder, r rune) {
	switch {
	case r == '\n':
		out.WriteString(`\n`)
	case r == '\t':
		out.WriteString(`\t`)
	case r == '\r':
		out.WriteString(`\r`)
	case r == '\f':
		out.WriteString(`\f`)
	case r < 0x20 || r >= 0x7f && r <= 0xff:
		fmt.Fprintf(out, `\x%02X`, r)
	default:
		out.WriteRune(r)
	}
}
