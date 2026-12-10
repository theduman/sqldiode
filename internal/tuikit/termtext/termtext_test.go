package termtext

import "testing"

func TestLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain ünïcode":           "plain ünïcode",
		"a\nb\r\nc\rd":            "a⏎b⏎c⏎d",
		"a\tb":                    "a b",
		"\x1b[31mred":             "␛[31mred",
		"bell\x07 bs\x08 nul\x00": "bell␇ bs␈ nul␀",
		"del\x7f c1\u009b31m":     "del␡ c1�31m",
	} {
		if got := Line(in); got != want {
			t.Errorf("Line(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBlock(t *testing.T) {
	for in, want := range map[string]string{
		"a\nb\r\nc\rd":                 "a\nb\nc\nd",
		"\tx":                          "    x",
		"\x1b]8;;https://evil\x07link": "␛]8;;https://evil␇link",
	} {
		if got := Block(in); got != want {
			t.Errorf("Block(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFrame(t *testing.T) {
	for in, want := range map[string]string{
		// what the UI draws with stays
		"\x1b[1;38;2;1;2;3mbold\x1b[m \x1b[4:3mcurly\x1b[0m\nnext": "\x1b[1;38;2;1;2;3mbold\x1b[m \x1b[4:3mcurly\x1b[0m\nnext",
		// hyperlinks lose the link, keep the text
		"a\x1b]8;;https://evil\x07LINK\x1b]8;;\x1b\\b": "aLINKb",
		// clipboard write, screen clear, cursor moves, title, bell, C1, DEL
		"\x1b]52;c;aGk=\x07x\x1b[2J\x1b[H\x1b[3A\x1b]0;t\x07y\x07\u009b1mz\x7f": "xy1mz",
		// two-byte escapes and a lone ESC
		"\x1b7a\x1b8b\x1b": "ab",
		// an unterminated OSC ends at its line
		"a\x1b]8;;evil\nb": "a\nb",
		// invalid UTF-8
		"a\xffb": "a�b",
	} {
		if got := Frame(in); got != want {
			t.Errorf("Frame(%q) = %q, want %q", in, got, want)
		}
	}
}
