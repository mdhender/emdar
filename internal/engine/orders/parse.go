package orders

import "fmt"

// Command is one command line of an order section.
type Command struct {
	// Verb is the command's verb, or Undefined if the command word is
	// missing or not recognized.
	Verb Verb
	// LineNo is the 1-based number of the line in the order file.
	LineNo int
	// Line is the line as the C engine logs it, always ending in a newline.
	// "!!! Order ignored" messages quote it. It is the first 255 bytes of
	// the line, with the last replaced by a newline when the line is cut
	// there, and never changes; the scanner works on its own copy of the
	// whole line.
	Line string
	// buf is the whole line, which the C engine parses. It differs from
	// Line only when the line is longer than 255 bytes or has no newline.
	buf string
	// Args is the position in the line just after the command word.
	Args int
	// Body holds the lines that follow a verb that carries a body (MESSAGE),
	// up to but not including the line that starts with ZZZ.
	Body []string
	// Unterminated is set when the file ended before the body's ZZZ line.
	Unterminated bool
}

// Scanner returns a scanner over the command's arguments.
func (c Command) Scanner() *Scanner {
	if c.buf == "" {
		return NewScanner(c.Line, c.Args)
	}
	return NewScanner(c.buf, c.Args)
}

// Order is a command whose arguments have been parsed. Each verb that has a
// parser defines its own Order type.
type Order interface {
	// Verb returns the order's verb.
	Verb() Verb
}

// ParseFunc parses a command's arguments into a typed Order. It returns an
// *IgnoredError for a command that the C engine would reject on its text
// alone.
type ParseFunc func(Command) (Order, error)

// Syntax describes how a section reads one verb.
type Syntax struct {
	// Body is set for a verb whose command is followed by lines of text
	// ending with a line that starts with ZZZ (MESSAGE).
	Body bool
	// Parse parses the arguments. It is nil for a verb whose parser has not
	// been written yet; the entry then carries only the Command.
	Parse ParseFunc
}

// Grammar is the verb table for one order section. Each phase that takes
// orders reads its section with the section's Grammar.
type Grammar struct {
	Section Section
	Verbs   map[Verb]Syntax
}

// GrammarFor returns the grammar for section s: every verb the section
// accepts, with the parsers written so far. It returns a fresh table on
// every call, so callers may change it.
func GrammarFor(s Section) Grammar {
	g := Grammar{Section: s, Verbs: map[Verb]Syntax{}}
	for _, v := range s.Verbs() {
		g.Verbs[v] = Syntax{Body: v == Message, Parse: parserFor(s, v)}
	}
	return g
}

// parserFor returns the parser for verb v in section s, or nil if it has
// not been written yet. Phase issues add their verbs here.
func parserFor(s Section, v Verb) ParseFunc {
	switch v {
	case Ally:
		return parseAlly
	case Enemy, Neutral:
		return parseDeclaration(v)
	case Message:
		return parseMessage
	case Battle:
		return parseBattle
	case Summary:
		return parseSummary
	case Withdraw:
		return parseWithdraw
	case Haven:
		return parseHaven
	case Engage:
		return parseEngage(s)
	case Target:
		return parseTarget
	case Attack, Hijack:
		return parseAttack(v)
	case Hide:
		if s == SectionProduction {
			return parseHideColony
		}
		return parseHideShip
	case Ambush, Intercept:
		return parseSpend(v)
	case Deep, Destroy, Land, Orbit, Scan, Unload, Jump, Pjump, Move, Wormhole, Upgrade, Telescope:
		return parseShipOrder(v)
	case Teach:
		return parseTeach
	case Terraform:
		return parseTerraform
	case Production:
		return parseProduction
	case Build, Continue, Ibuild, Icontinue:
		return parseBuild(v)
	case Develop:
		return parseDevelop
	case Estimate:
		return parseEstimate
	case Recycle:
		return parseRecycle
	case Research:
		return parseResearch
	case Shipyard:
		return parseShipyard
	case Visited:
		return parseVisited
	case Repair:
		return parseRepair
	case Base:
		return parseBase
	case Transfer:
		return parseTransfer
	case Install:
		return parseInstall
	case Send:
		return parseSend
	case Disband:
		return parseDisband
	case Name:
		return parseName
	}
	return nil
}

// Entry is one command of a parsed section.
type Entry struct {
	Command
	// Order is the parsed order, or nil if the verb has no parser or the
	// command was rejected. A rejected WITHDRAW or HAVEN keeps the values
	// read before the bad one, which the C engine applies.
	Order Order
	// Err is set for a rejected command; it is an *IgnoredError for the
	// rejections the C engine logs as "!!! Order ignored".
	Err error
}

// Orders is one section of one species' orders.
type Orders struct {
	Section Section
	// Found is set if the file has the section's START line.
	Found bool
	// Entries are the section's commands in file order. The END line, and
	// the end of the file, close the section and are not included.
	Entries []Entry
	// LastLine is the last line the C engine read from the file when it
	// stopped reading the section: the END line, or the file's last line
	// when there is no END or no section; empty if it read none. It keeps
	// it in a global (original_line), and the jump phase quotes it when it
	// refuses a combat withdrawal that runs after the orders.
	LastLine string
}

// Parse reads the section of order text src that g describes. It finds the
// first START line for the section, then reads commands until END or the
// end of the file. A command the section does not accept, or whose command
// word is not recognized, gets an *IgnoredError with the reason the C
// engine logs.
func Parse(src []byte, g Grammar) (out Orders) {
	out = Orders{Section: g.Section}
	r := newReader(src)
	defer func() { out.LastLine = r.last }()
	if !r.findSection(g.Section) {
		return out
	}
	out.Found = true
	for {
		cmd, ok := r.command()
		if !ok || cmd.Verb == End {
			return out
		}
		syn, accepted := g.Verbs[cmd.Verb]
		switch {
		case cmd.Verb == Undefined:
			out.Entries = append(out.Entries, Entry{Command: cmd, Err: ignored(cmd, g.Section.UnknownReason())})
			continue
		case !accepted:
			out.Entries = append(out.Entries, Entry{Command: cmd, Err: ignored(cmd, g.Section.InvalidReason())})
			continue
		}
		if syn.Body {
			cmd.Body, cmd.Unterminated = r.body()
		}
		e := Entry{Command: cmd}
		if syn.Parse != nil {
			e.Order, e.Err = syn.Parse(cmd)
		}
		out.Entries = append(out.Entries, e)
	}
}

// body reads the lines of a MESSAGE up to the line whose first three
// characters, after spaces, tabs and commas, are ZZZ. It reports true if the
// file ends first.
// fhc: the copy loop of do_MESSAGE_command.
func (r *reader) body() ([]string, bool) {
	var lines []string
	for {
		line, _, ok := r.readln()
		if !ok {
			return lines, true
		}
		sc := NewScanner(line, 0)
		sc.SkipWhitespace()
		p := sc.Pos()
		if toupper(at(line, p)) == 'Z' && toupper(at(line, p+1)) == 'Z' && toupper(at(line, p+2)) == 'Z' {
			return lines, false
		}
		lines = append(lines, logLine(line))
	}
}

// IgnoredError is a command the C engine rejects with an "!!! Order
// ignored" message.
type IgnoredError struct {
	// Line is the order line the message quotes.
	Line string
	// Reason is the message's last line, without the "!!! " prefix.
	Reason string
}

func (e *IgnoredError) Error() string {
	return fmt.Sprintf("order ignored: %s", e.Reason)
}

// Log returns the message as the C engine writes it to the species log.
func (e *IgnoredError) Log() string {
	return IgnoredLog(e.Line, e.Reason)
}

// IgnoredLog returns the "!!! Order ignored" message for line, whose text
// normally ends in a newline, and reason.
func IgnoredLog(line, reason string) string {
	return "!!! Order ignored:\n!!! " + line + "!!! " + reason + "\n"
}

func ignored(c Command, reason string) *IgnoredError {
	return &IgnoredError{Line: c.Line, Reason: reason}
}

// Handler executes one entry against the phase state S.
type Handler[S any] func(state S, e Entry) error

// Dispatcher runs a section's entries by verb. A phase registers a Handler
// for each verb it executes.
type Dispatcher[S any] struct {
	// Handlers maps each verb to its handler.
	Handlers map[Verb]Handler[S]
	// Rejected handles an entry the parser rejected (Err set), typically by
	// logging its IgnoredError.
	Rejected Handler[S]
}

// UnhandledVerbError reports an entry whose verb has no handler.
type UnhandledVerbError struct {
	Section Section
	Verb    Verb
	LineNo  int
}

func (e *UnhandledVerbError) Error() string {
	return fmt.Sprintf("orders: %s section, line %d: no handler for %s", e.Section, e.LineNo, e.Verb)
}

// Run executes the entries of o in order. It stops at the first error a
// handler returns, or at an entry with no handler.
func (d Dispatcher[S]) Run(state S, o Orders) error {
	for _, e := range o.Entries {
		h := d.Handlers[e.Verb]
		if e.Err != nil {
			h = d.Rejected
		}
		if h == nil {
			return &UnhandledVerbError{Section: o.Section, Verb: e.Verb, LineNo: e.LineNo}
		}
		if err := h(state, e); err != nil {
			return err
		}
	}
	return nil
}
