// Package termtext keeps text from the database from steering the terminal.
// A value, a name or an error message may hold escape sequences (colors,
// hyperlinks, clipboard writes, cursor moves) or other control characters;
// written as they are, the terminal would act on them.
//
// Line and Block make such text visible instead (ESC → ␛, BEL → ␇, …) and
// are used where database text enters the UI. Frame is the last line of
// defense on the whole rendered screen: it lets through only the color and
// style sequences (SGR) the UI draws with, and drops everything else.
package termtext

import (
	"strings"
	"unicode/utf8"
)

// Line makes s safe for one line: line breaks become ⏎, a tab a space.
func Line(s string) string {
	if clean(s, false) {
		return s
	}
	return convert(s, false)
}

// Block makes s safe for a multi-line view: line breaks are kept (\r\n and
// \r become \n), a tab becomes four spaces.
func Block(s string) string {
	if clean(s, true) {
		return s
	}
	return convert(s, true)
}

// clean reports whether s has nothing to convert.
func clean(s string, multiline bool) bool {
	for _, r := range s {
		if isControl(r) && !(multiline && r == '\n') {
			return false
		}
	}
	return true
}

func convert(s string, multiline bool) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '\r' && strings.HasPrefix(s[i:], "\r\n"):
			size = 2
			fallthrough
		case r == '\n', r == '\r':
			if multiline {
				b.WriteByte('\n')
			} else {
				b.WriteRune('⏎')
			}
		case r == '\t':
			if multiline {
				b.WriteString("    ")
			} else {
				b.WriteByte(' ')
			}
		case r < 0x20:
			b.WriteRune(0x2400 + r) // control pictures: ␀ … ␟ (ESC → ␛)
		case r == 0x7f:
			b.WriteRune('␡')
		case r >= 0x80 && r <= 0x9f: // C1 controls, e.g. U+009B is CSI
			b.WriteRune('�')
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}

// Frame returns the rendered screen with every escape sequence other than
// SGR (ESC [ digits ; : … m) removed, and every control character other
// than \n. Escape sequences that wrap text (a hyperlink) lose the wrapper
// and keep the text.
func Frame(s string) string {
	if !needsFrame(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			n, keep := escape(s[i:])
			if keep {
				b.WriteString(s[i : i+n])
			}
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '\n':
			b.WriteByte('\n')
		case isControl(r):
		case r == utf8.RuneError && size == 1:
			b.WriteRune('�')
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// needsFrame reports whether s has anything Frame would change. SGR alone
// does not count, so the common screen is returned as it is.
func needsFrame(s string) bool {
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			n, keep := escape(s[i:])
			if !keep {
				return true
			}
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r != '\n' && isControl(r)) || (r == utf8.RuneError && size == 1) {
			return true
		}
		i += size
	}
	return false
}

// escape returns the length of the escape sequence at the start of s and
// whether it is SGR. An unterminated sequence ends at the end of its line,
// so a broken one cannot swallow the rest of the screen.
func escape(s string) (n int, sgr bool) {
	line := len(s)
	if j := strings.IndexByte(s, '\n'); j >= 0 {
		line = j
	}
	if len(s) < 2 || line < 2 {
		return 1, false
	}
	switch s[1] {
	case '[': // CSI: parameters and intermediates, then a final byte @ … ~
		for j := 2; j < line; j++ {
			c := s[j]
			if c >= 0x40 && c <= 0x7e {
				return j + 1, c == 'm' && sgrParams(s[2:j])
			}
			if c < 0x20 || c > 0x3f {
				return j, false // not a valid CSI: drop what came so far
			}
		}
		return line, false
	case ']', 'P', '_', '^', 'X': // OSC, DCS, APC, PM, SOS: until BEL or ST
		for j := 2; j < line; j++ {
			if s[j] == 0x07 {
				return j + 1, false
			}
			if s[j] == 0x1b && j+1 < line && s[j+1] == '\\' {
				return j + 2, false
			}
		}
		return line, false
	}
	return 2, false // two-byte escape (ESC c, ESC 7, …)
}

func sgrParams(p string) bool {
	for i := 0; i < len(p); i++ {
		if c := p[i]; (c < '0' || c > '9') && c != ';' && c != ':' {
			return false
		}
	}
	return true
}
