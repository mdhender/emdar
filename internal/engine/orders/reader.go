package orders

// Line limits of the C engine's reader: fgets reads at most fgetsSize-1
// bytes at a time, so a longer line arrives in pieces. The engine parses
// the whole piece but keeps only its first lineSize-1 bytes to quote in
// logs and messages (readln in internal/game/engine.go).
const (
	fgetsSize = 1024
	lineSize  = 256
)

// splitLines splits order text into the lines the C engine parses. Each line
// ends at its first carriage return or newline, which becomes a single
// newline; anything after it in the same fgets piece is dropped.
func splitLines(src []byte) []string {
	var lines []string
	for len(src) > 0 {
		n := 0
		for n < len(src) && n < fgetsSize-1 {
			n++
			if src[n-1] == '\n' {
				break
			}
		}
		piece := src[:n]
		src = src[n:]
		for i, c := range piece {
			if c == '\r' || c == '\n' {
				piece = append(piece[:i:i], '\n')
				break
			}
		}
		lines = append(lines, string(piece))
	}
	return lines
}

// logLine returns the part of a parsed line that the C engine keeps to quote
// in logs and messages: its first 255 bytes, which can drop the newline.
func logLine(line string) string {
	if len(line) > lineSize-1 {
		return line[:lineSize-1]
	}
	return line
}

// quotedLine returns the copy of a command line that the C engine quotes in
// "!!!" messages: logLine's copy, always ending in a newline. A line with
// none (the last line of a file, or one cut at 255 bytes) gets one, which
// replaces the last byte when the copy fills the C buffer (v7.5.16).
// fhc: skip_junk.
func quotedLine(line string) string {
	q := logLine(line)
	if len(q) == 0 || q[len(q)-1] != '\n' {
		if len(q) == lineSize-1 {
			q = q[:len(q)-1]
		}
		q += "\n"
	}
	return q
}

// reader walks the lines of one species' order file the way the C engine's
// command parser does.
type reader struct {
	lines      []string
	next       int  // index of the next line to read
	justOpened bool // no command line read yet: skip a mail header
	// last is the quoted copy of the last line command read, blank lines
	// and comments included (fhc's original_line).
	last string
}

func newReader(src []byte) *reader {
	return &reader{lines: splitLines(src), justOpened: true}
}

// readln returns the next line and its 1-based line number, or false at the
// end of the file.
func (r *reader) readln() (string, int, bool) {
	if r.next >= len(r.lines) {
		return "", 0, false
	}
	r.next++
	return r.lines[r.next-1], r.next, true
}

// command reads the next command line, skipping blank lines, comments and a
// leading mail header, and identifies its verb from the first three letters
// of the command word. It returns false at the end of the file.
// fhc: skip_junk and get_command.
func (r *reader) command() (Command, bool) {
again:
	line, no, ok := r.readln()
	if !ok {
		return Command{}, false
	}
	if r.justOpened {
		if at(line, 0) == '\n' {
			goto again
		}
		r.justOpened = false
		if len(line) >= 5 && line[:5] == "From " {
			// A mail header runs to the first empty line.
			for {
				line, _, ok = r.readln()
				if !ok {
					return Command{}, false
				}
				if at(line, 0) == '\n' {
					break
				}
			}
			goto again
		}
	}
	r.last = quotedLine(line)

	p := 0
skip:
	for {
		switch at(line, p) {
		case ';', '\n':
			goto again
		case '\t', ' ', ',':
			p++
		default:
			break skip
		}
	}

	cmd := Command{LineNo: no, Line: quotedLine(line), buf: line}
	var word [3]byte
	for i := range word {
		c := at(line, p)
		if !isalpha(c) {
			cmd.Args = p
			return cmd, true // Verb Undefined: missing command word.
		}
		word[i] = toupper(c)
		p++
	}
	for {
		c := at(line, p)
		if c == '\t' || c == '\n' || c == ' ' || c == ',' || c == ';' || c == 0 {
			break
		}
		p++
	}
	cmd.Verb = lookupVerb(string(word[:]))
	cmd.Args = p
	return cmd, true
}

// findSection advances past the START line of section s. It reports false
// if the file has no such section. MESSAGE bodies are skipped, since they
// may contain a line that starts with "start".
// fhc: the "Search for START ..." loop of each phase.
func (r *reader) findSection(s Section) bool {
	for {
		cmd, ok := r.command()
		if !ok {
			return false
		}
		if cmd.Verb == Message {
			for cmd.Verb != Zzz {
				if cmd, ok = r.command(); !ok {
					return false
				}
				if cmd.Verb == Undefined && s.messageSkipStopsAtUnknown() {
					break
				}
			}
			continue
		}
		if cmd.Verb != Start {
			continue
		}
		sc := cmd.Scanner()
		sc.SkipWhitespace()
		var kw []byte
		for range 3 {
			c := sc.Peek()
			if c == 0 {
				break
			}
			kw = append(kw, toupper(c))
			sc.pos++
		}
		if string(kw) == s.keyword() {
			return true
		}
	}
}

// at reads byte i of s, or 0 (the C string terminator) past either end.
func at(s string, i int) byte {
	if i < 0 || i >= len(s) {
		return 0
	}
	return s[i]
}

// ASCII-only character classes, matching the C engine's locale.

func isdigit(c byte) bool { return c >= '0' && c <= '9' }

func isalpha(c byte) bool { return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') }

func isalnum(c byte) bool { return isalpha(c) || isdigit(c) }

func toupper(c byte) byte {
	if c >= 'a' && c <= 'z' {
		return c - ('a' - 'A')
	}
	return c
}

// upper returns s with ASCII letters in upper case.
func upper(s string) string {
	b := []byte(s)
	for i, c := range b {
		b[i] = toupper(c)
	}
	return string(b)
}
