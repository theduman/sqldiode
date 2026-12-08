package readonly

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNotReadOnly is returned by CheckSQL for any statement that is not a
// plain read.
var ErrNotReadOnly = errors.New("read-only guard: query rejected")

// forbidden words may never appear as bare (unquoted) tokens. A quoted
// identifier such as `update` or a string such as 'set' is still fine.
var forbidden = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true, "MERGE": true,
	"DROP": true, "ALTER": true, "CREATE": true, "TRUNCATE": true, "RENAME": true,
	"GRANT": true, "REVOKE": true, "LOCK": true, "UNLOCK": true, "SHARE": true,
	"CALL": true, "LOAD": true, "HANDLER": true, "SET": true, "DO": true,
	"INTO": true, "OUTFILE": true, "DUMPFILE": true, "KILL": true, "SHUTDOWN": true,
	"FLUSH": true, "RESET": true, "PURGE": true, "INSTALL": true, "UNINSTALL": true,
	"ANALYZE": true, "OPTIMIZE": true, "REPAIR": true, "PREPARE": true, "EXECUTE": true,
	"DEALLOCATE": true, "START": true, "BEGIN": true, "COMMIT": true, "ROLLBACK": true,
	"SAVEPOINT": true, "XA": true, "USE": true, "GET_LOCK": true, "RELEASE_LOCK": true,
	"RELEASE_ALL_LOCKS": true, "SLEEP": true, "BENCHMARK": true, "LOAD_FILE": true,
	// replication waits block like SLEEP
	"SOURCE_POS_WAIT": true, "MASTER_POS_WAIT": true, "WAIT_FOR_EXECUTED_GTID_SET": true,
	"WAIT_UNTIL_SQL_THREAD_AFTER_GTIDS": true,
}

// allowed SHOW forms (first words after SHOW).
var showForms = [][]string{
	{"GRANTS"},
	{"CREATE", "TABLE"},
	{"CREATE", "VIEW"},
}

// CheckSQL is the last gate before anything reaches the server. It accepts
// only a single SELECT statement or one of a few SHOW forms, with no comments,
// no statement separators and no write/lock keywords outside quotes.
func CheckSQL(q string) error {
	t := strings.TrimLeft(q, " \t\r\n")
	if t == "" || !(t[0] >= 'a' && t[0] <= 'z' || t[0] >= 'A' && t[0] <= 'Z') {
		return fmt.Errorf("%w: query must start with a keyword", ErrNotReadOnly)
	}
	words, err := scan(q)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotReadOnly, err)
	}
	if len(words) == 0 {
		return fmt.Errorf("%w: empty query", ErrNotReadOnly)
	}
	start := 1
	switch words[0] {
	case "SELECT":
	case "SHOW":
		matched := false
		for _, form := range showForms {
			if len(words) >= 1+len(form) && equalWords(words[1:1+len(form)], form) {
				matched = true
				start = 1 + len(form)
				break
			}
		}
		if !matched {
			return fmt.Errorf("%w: this SHOW form is not allowed", ErrNotReadOnly)
		}
	default:
		return fmt.Errorf("%w: starts with %s (only SELECT/SHOW)", ErrNotReadOnly, words[0])
	}
	for _, w := range words[start:] {
		if forbidden[w] {
			return fmt.Errorf("%w: forbidden word %s", ErrNotReadOnly, w)
		}
	}
	return nil
}

// orderByForbidden are clauses that could extend the statement past ORDER BY.
var orderByForbidden = map[string]bool{
	"SELECT": true, "FROM": true, "UNION": true, "LIMIT": true, "OFFSET": true, "PROCEDURE": true,
	"WINDOW": true, "HAVING": true, "WHERE": true, "GROUP": true, "FOR": true,
}

// CheckFragment validates a user-typed WHERE condition or ORDER BY list
// before it is embedded into a SELECT. It rejects separators, comments,
// unterminated quotes, unbalanced parentheses (so the fragment cannot close
// the surrounding "WHERE (…)") and write/lock keywords. The complete
// statement is checked again by CheckSQL, and the session itself is
// read-only on the server.
func CheckFragment(f string, orderBy bool) error {
	words, err := scan(f)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotReadOnly, err)
	}
	if err := parensBalanced(f); err != nil {
		return fmt.Errorf("%w: %v", ErrNotReadOnly, err)
	}
	for _, w := range words {
		if forbidden[w] {
			return fmt.Errorf("%w: forbidden word %s (if it is a column name, write `%s`)", ErrNotReadOnly, w, strings.ToLower(w))
		}
		if orderBy && orderByForbidden[w] {
			return fmt.Errorf("%w: %s is not allowed in ORDER BY", ErrNotReadOnly, w)
		}
	}
	return nil
}

func parensBalanced(q string) error {
	depth := 0
	for i := 0; i < len(q); {
		switch c := q[i]; {
		case c == '`' || c == '\'' || c == '"':
			end, err := skipQuoted(q, i)
			if err != nil {
				return err
			}
			i = end
			continue
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth < 0 {
				return errors.New("unmatched ')'")
			}
		}
		i++
	}
	if depth != 0 {
		return errors.New("unclosed '('")
	}
	return nil
}

func equalWords(a, b []string) bool {
	for i := range b {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// scan returns the bare (unquoted) words of q, upper-cased. It rejects
// statement separators, comments and unterminated quotes.
func scan(q string) ([]string, error) {
	var words []string
	i := 0
	for i < len(q) {
		c := q[i]
		switch {
		case c == '`' || c == '\'' || c == '"':
			end, err := skipQuoted(q, i)
			if err != nil {
				return nil, err
			}
			// MySQL still calls a built-in function whose name is quoted:
			// `LOAD_FILE`('/etc/passwd') works. A quoted identifier
			// followed by '(' is a call, so its name counts as a word.
			if c != '\'' && nextNonSpace(q, end) == '(' {
				name := strings.ReplaceAll(q[i+1:end-1], string(c)+string(c), string(c))
				words = append(words, strings.ToUpper(name))
			}
			i = end
		case c == ';':
			return nil, errors.New("';' is not allowed")
		case c == '#':
			return nil, errors.New("comments are not allowed")
		case c == '-' && i+1 < len(q) && q[i+1] == '-':
			return nil, errors.New("comments are not allowed")
		case c == '/' && i+1 < len(q) && q[i+1] == '*':
			return nil, errors.New("comments are not allowed")
		case isWordByte(c):
			j := i
			for j < len(q) && isWordByte(q[j]) {
				j++
			}
			words = append(words, strings.ToUpper(q[i:j]))
			i = j
		default:
			i++
		}
	}
	return words, nil
}

func nextNonSpace(q string, i int) byte {
	for ; i < len(q); i++ {
		if c := q[i]; c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return c
		}
	}
	return 0
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// skipQuoted returns the index just after the quoted section starting at i.
// Backticks escape by doubling; strings escape by doubling or backslash.
//
// A backslash right before the quote character is rejected: whether it
// escapes the quote depends on the server's sql_mode (NO_BACKSLASH_ESCAPES,
// and ANSI_QUOTES for double quotes). If the guard and the server disagreed
// on where a string ends, a forbidden word could hide inside what the guard
// thinks is a string: under ANSI_QUOTES the server reads 1"\" as a quoted
// name, so SLEEP in SELECT 1"\", SLEEP(1), '"\'... was outside any string.
// Without that sequence both readings agree. A quote is escaped by doubling.
func skipQuoted(q string, i int) (int, error) {
	quote := q[i]
	j := i + 1
	for j < len(q) {
		switch {
		case q[j] == '\\' && quote != '`':
			if j+1 < len(q) && q[j+1] == quote {
				return 0, fmt.Errorf("a backslash before %c is not allowed; write %c%c to put a quote in a string", quote, quote, quote)
			}
			j += 2
		case q[j] == quote:
			if j+1 < len(q) && q[j+1] == quote {
				j += 2
				continue
			}
			return j + 1, nil
		default:
			j++
		}
	}
	return 0, errors.New("unclosed quote")
}

// Qualifiers returns the first part of every dotted name in q: "shop" for
// shop.orders, shop.orders.id and `shop` . `orders`. Without a parser an
// alias (o.id) looks the same, so callers must treat the result as "names
// that may be databases". Backtick- and double-quoted names count (double
// quotes are identifiers under ANSI_QUOTES); single-quoted strings do not.
// q must already have passed CheckSQL (no comments).
func Qualifiers(q string) ([]string, error) {
	type token struct {
		ident string
		dot   bool
	}
	var toks []token
	for i := 0; i < len(q); {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '\'':
			end, err := skipQuoted(q, i)
			if err != nil {
				return nil, err
			}
			toks = append(toks, token{})
			i = end
		case c == '`' || c == '"':
			end, err := skipQuoted(q, i)
			if err != nil {
				return nil, err
			}
			name := q[i+1 : end-1]
			name = strings.ReplaceAll(name, string(c)+string(c), string(c))
			toks = append(toks, token{ident: name})
			i = end
		case c == '.':
			toks = append(toks, token{dot: true})
			i++
		case isWordByte(c):
			j := i
			for j < len(q) && isWordByte(q[j]) {
				j++
			}
			toks = append(toks, token{ident: q[i:j]})
			i = j
		default:
			toks = append(toks, token{})
			i++
		}
	}
	var out []string
	for i, t := range toks {
		if t.ident != "" && i+1 < len(toks) && toks[i+1].dot && (i == 0 || !toks[i-1].dot) {
			out = append(out, t.ident)
		}
	}
	return out, nil
}
