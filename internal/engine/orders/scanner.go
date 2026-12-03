package orders

import (
	"bytes"

	"github.com/mdhender/emdar/internal/model"
)

// Scanner reads the arguments of one order line. Its methods are the C
// engine's argument tokenizers; each starts at the current position, skips
// leading separators (space, tab and comma), and leaves the position after
// what it read. FixSeparator edits the scanner's copy of the line, so Line
// can differ from the text the scanner started with. The C engine never
// logs that copy: messages quote Command.Line, which keeps the original
// text.
type Scanner struct {
	line []byte
	pos  int
}

// NewScanner returns a scanner over line, positioned at pos.
func NewScanner(line string, pos int) *Scanner {
	return &Scanner{line: []byte(line), pos: pos}
}

// Line returns the line as it now stands.
func (s *Scanner) Line() string { return string(s.line) }

// Pos returns the current position.
func (s *Scanner) Pos() int { return s.pos }

// SetPos moves to position p, to back up after a failed attempt.
func (s *Scanner) SetPos(p int) { s.pos = p }

// Peek returns the byte at the current position, or 0 at the end of the line.
func (s *Scanner) Peek() byte { return s.at(s.pos) }

// Rest returns the line from the current position.
func (s *Scanner) Rest() string {
	if s.pos >= len(s.line) {
		return ""
	}
	return string(s.line[s.pos:])
}

func (s *Scanner) at(i int) byte {
	if i < 0 || i >= len(s.line) {
		return 0
	}
	return s.line[i]
}

// SkipWhitespace skips spaces, tabs and commas.
// fhc: skip_whitespace.
func (s *Scanner) SkipWhitespace() {
	for {
		switch s.Peek() {
		case '\t', ' ', ',':
			s.pos++
		default:
			return
		}
	}
}

// Value reads a decimal integer with an optional sign. It reports false,
// leaving the position after any separators, if no number is there.
// fhc: get_value.
func (s *Scanner) Value() (int, bool) {
	s.SkipWhitespace()
	i := s.pos
	c := s.at(i)
	negative := c == '-'
	if c == '+' || c == '-' {
		i++
		c = s.at(i)
	}
	if !isdigit(c) {
		return 0, false
	}
	v := 0
	for ; isdigit(s.at(i)); i++ {
		v = 10*v + int(s.at(i)-'0')
	}
	if negative {
		v = -v
	}
	s.pos = i
	return v, true
}

// maxNameLen is the longest name the C engine keeps; the rest is dropped.
const maxNameLen = 31

// Name reads a name: everything up to the next comma, tab, semicolon or end
// of line, less trailing spaces and cut to 31 bytes. The terminating comma,
// tab or newline is consumed; a semicolon is not.
// fhc: get_name.
func (s *Scanner) Name() string {
	s.SkipWhitespace()
	var name []byte
	for {
		c := s.Peek()
		if c == ';' || c == 0 {
			break
		}
		s.pos++
		if c == ',' || c == '\t' || c == '\n' {
			break
		}
		if len(name) < maxNameLen {
			name = append(name, c)
		}
	}
	return string(bytes.TrimRight(name, " "))
}

// AbbrKind classifies a class abbreviation.
type AbbrKind int

// The kinds of class abbreviation.
const (
	AbbrUnknown AbbrKind = iota
	AbbrTech             // a technology: MI, MA, ML, GV, LS, BI
	AbbrItem             // an item: RM, IU, SG1, ...
	AbbrShip             // a ship class: PB, ..., BA, TR5S
	AbbrPlanet           // PL
	AbbrSpecies          // SP
)

// Abbr is a class abbreviation read by ClassAbbr.
type Abbr struct {
	Kind AbbrKind
	// Index is the technology, item or ship class index, for those kinds.
	Index int
	// Tonnage is the ship's tonnage in 10,000-ton units as the abbreviation
	// gives it: the class tonnage, or for a transport the digits after TR.
	Tonnage int
	// SubLight is set for a ship class written with an S suffix.
	SubLight bool
}

// techAbbr holds the technology abbreviations, by tech index.
var techAbbr = [6]string{"MI", "MA", "ML", "GV", "LS", "BI"}

// ClassAbbr reads a class abbreviation: a technology, item, ship class,
// "PL" or "SP". On failure the position may have moved past part of the
// word, as in the C engine; callers that need to retry save the position
// first.
// fhc: get_class_abbr.
func (s *Scanner) ClassAbbr() Abbr {
	s.SkipWhitespace()
	if !isalnum(s.Peek()) {
		return Abbr{}
	}
	word := []byte{toupper(s.Peek())}
	s.pos++
	if !isalnum(s.Peek()) {
		return Abbr{}
	}
	word = append(word, toupper(s.Peek()))
	s.pos++

	// The rest of the word is appended as written, not upper-cased.
	digitStart := s.pos
	for isalnum(s.Peek()) {
		word = append(word, s.Peek())
		s.pos++
	}
	text := string(word)

	for i, a := range techAbbr {
		if text == a {
			return Abbr{Kind: AbbrTech, Index: i}
		}
	}
	for i, a := range model.ItemAbbr {
		if text == a {
			return Abbr{Kind: AbbrItem, Index: i}
		}
	}
	for i, a := range model.ShipAbbr {
		if text[:2] != a {
			continue
		}
		s.pos = digitStart
		ab := Abbr{Kind: AbbrShip, Index: i, Tonnage: model.ShipTonnage[i]}
		if i == model.TR {
			ab.Tonnage = 0
			for isdigit(s.Peek()) {
				ab.Tonnage = 10*ab.Tonnage + int(s.Peek()-'0')
				s.pos++
			}
		}
		if toupper(s.Peek()) == 'S' {
			ab.SubLight = true
			s.pos++
		}
		if isalnum(s.Peek()) {
			break // Trailing garbage: not a ship class.
		}
		return ab
	}
	switch text {
	case "PL":
		return Abbr{Kind: AbbrPlanet}
	case "SP":
		return Abbr{Kind: AbbrSpecies}
	}
	return Abbr{}
}

// NameRef is a reference to a named ship, planet or species, as written.
// The C engine reads such a reference as an optional class abbreviation and
// a name, and when the abbreviation does not match the kind it is looking
// for, retries treating the abbreviation as part of the name ("Seeker" is
// not an abbreviation, so try the whole word). Which reading applies, and
// where the following arguments start, depends on the names in the game, so
// both readings are kept for the phase to resolve.
type NameRef struct {
	// Abbr is the class abbreviation the reference starts with, if any.
	Abbr Abbr
	// Name is the name read after the abbreviation, and NameEnd the
	// position after it.
	Name    string
	NameEnd int
	// Bare is the name read from the start, abbreviation included, and
	// BareEnd the position after it.
	Bare    string
	BareEnd int
}

// NameRef reads a reference to a named ship, planet or species and leaves
// the position after its Name reading.
// fhc: the parsing half of get_ship, get_location and get_species_name.
func (s *Scanner) NameRef() NameRef {
	start := s.pos
	var r NameRef
	r.Abbr = s.ClassAbbr()
	r.Name = s.Name()
	r.NameEnd = s.pos
	s.pos = start
	r.Bare = s.Name()
	r.BareEnd = s.pos
	s.pos = r.NameEnd
	return r
}

// FixSeparator tries to repair a line with a missing comma or tab after the
// next argument, by turning a space into a comma. Call it only after an
// argument failed to parse, then back up and parse again. The position is
// left unchanged.
// fhc: fix_separator.
func (s *Scanner) FixSeparator() {
	s.SkipWhitespace()
	if isdigit(s.Peek()) {
		return // Nothing can be done.
	}
	if bytes.IndexByte(s.line[min(s.pos, len(s.line)):], ' ') < 0 {
		return
	}
	fixed := false

	// Look for a ship, planet or species abbreviation after the first word.
	// If a space precedes it, make the space a comma.
	start := s.pos
	first := s.ClassAbbr().Kind
	for {
		s.SkipWhitespace()
		before := s.pos - 1
		c := s.Peek()
		if c == '\n' || c == ';' || c == 0 {
			break
		}
		if !isalnum(c) {
			s.pos++ // Avoid an infinite loop.
			continue
		}
		if k := s.ClassAbbr().Kind; k == AbbrShip || k == AbbrPlanet || k == AbbrSpecies {
			if s.at(before) == ' ' {
				s.line[before] = ','
				fixed = true
			}
		}
	}
	s.pos = start
	if fixed {
		return
	}

	// Make every space that precedes a digit a comma. If that adds exactly
	// two or four commas, restore the first one, as in
	// "Jump TR1 Seeker,7,99,99,99" or "Build TR1 Seeker,7,50".
	numCommas, firstComma := 0, 0
	for p := start; ; {
		c := s.at(p)
		p++
		if c == '\n' || c == ';' || c == 0 {
			break
		}
		if c == ' ' && isdigit(s.at(p)) {
			s.line[p-1] = ','
			if numCommas == 0 {
				firstComma = p - 1
			}
			numCommas++
			fixed = true
		}
	}
	if fixed {
		if numCommas == 2 || numCommas == 4 {
			s.line[firstComma] = ' '
		}
		return
	}

	// Guess. If the first word is an abbreviation, put a comma after the
	// second word; otherwise put one after the first.
	p := start
	if first == AbbrShip || first == AbbrPlanet || first == AbbrSpecies {
		p = s.indexSpace(p) + 1
	}
	if p = s.indexSpace(p); p >= 0 {
		s.line[p] = ','
	}
}

// indexSpace returns the position of the first space at or after from, or
// -1, as fhc's strchr_from does.
func (s *Scanner) indexSpace(from int) int {
	from = max(from, 0)
	if from > len(s.line) {
		return -1
	}
	if i := bytes.IndexByte(s.line[from:], ' '); i >= 0 {
		return from + i
	}
	return -1
}
