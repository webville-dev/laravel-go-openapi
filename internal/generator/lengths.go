package generator

import "fmt"

const (
	// space matches what Laravel's TrimStrings trims from Latin-1 text,
	// in a form that both Go's and JavaScript's regular expressions read.
	space = `[\s\x85\xA0]`
	// nonSpace matches every character that space doesn't, which is what
	// the trimmed text starts and ends with.
	nonSpace = `[^\s\x85\xA0]`

	// maxRepeat is the largest count that Go's regular expressions repeat.
	// A longer limit is listed under x-rules instead.
	maxRepeat = 1000
)

// trimmedLength returns a pattern that matches text whose length, once the
// surrounding whitespace is trimmed, is from lo to hi characters. A
// negative hi is no upper limit. With blank, text that is empty once
// trimmed matches too, as an optional field's does: Laravel reads it as a
// field that wasn't sent, and skips its rules.
//
// It returns false when a limit is longer than a pattern can count.
func trimmedLength(lo, hi int, blank bool) (string, bool) {
	if hi > maxRepeat+2 || lo > maxRepeat+2 || (hi >= 0 && hi < lo) {
		return "", false
	}

	var core string
	switch {
	case lo <= 0 && hi < 0:
		return "", false
	case hi == 0:
		core = ""
	case lo <= 0:
		// Any text of up to hi characters between the spaces: trimming it
		// further only shortens it.
		return fmt.Sprintf(`^%s*[\s\S]{0,%d}%s*$`, space, hi, space), true
	case hi == 1:
		core = nonSpace
	case lo == 1 && hi < 0:
		core = nonSpace + `[\s\S]*`
		return fmt.Sprintf(`^%s*%s$`, space, alternative(core, blank)), true
	case lo == 1:
		core = fmt.Sprintf(`%s(?:[\s\S]{0,%d}%s)?`, nonSpace, hi-2, nonSpace)
	case hi < 0:
		// The trimmed text starts and ends with a character that isn't a
		// space, with at least lo-2 of any kind between them.
		core = fmt.Sprintf(`%s[\s\S]{%d,}%s`, nonSpace, lo-2, nonSpace)
	default:
		core = fmt.Sprintf(`%s[\s\S]{%d,%d}%s`, nonSpace, lo-2, hi-2, nonSpace)
	}

	return fmt.Sprintf(`^%s*%s%s*$`, space, alternative(core, blank), space), true
}

// alternative returns core, the pattern of the trimmed text, made optional
// when blank is set, so that text which is empty once trimmed matches too.
func alternative(core string, blank bool) string {
	if blank {
		return "(?:" + core + ")?"
	}

	return core
}

// lengthSentence says a string's limits in words, since the pattern that
// enforces them is hard to read.
func lengthSentence(lo, hi int) string {
	switch {
	case hi >= 0 && lo == hi:
		return fmt.Sprintf("Must be exactly %d characters, not counting surrounding whitespace.", lo)
	case hi >= 0 && lo > 1:
		return fmt.Sprintf("Must be %d to %d characters, not counting surrounding whitespace.", lo, hi)
	case hi >= 0:
		return fmt.Sprintf("Must be at most %d characters, not counting surrounding whitespace.", hi)
	}

	return fmt.Sprintf("Must be at least %d characters, not counting surrounding whitespace.", lo)
}

// lengthRule writes a string's limits as Laravel's rules.
func lengthRule(lo, hi int) string {
	switch {
	case hi >= 0 && lo > 1:
		return fmt.Sprintf("between:%d,%d", lo, hi)
	case hi >= 0:
		return fmt.Sprintf("max:%d", hi)
	}

	return fmt.Sprintf("min:%d", lo)
}
