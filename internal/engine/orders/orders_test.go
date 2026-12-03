package orders_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

func TestScannerTokens(t *testing.T) {
	sc := orders.NewScanner("  12, -3 TR12S Pioneer Two\t SG1 sp Foo ; note\n", 0)
	if v, ok := sc.Value(); !ok || v != 12 {
		t.Fatalf("Value = %d, %v; want 12, true", v, ok)
	}
	if v, ok := sc.Value(); !ok || v != -3 {
		t.Fatalf("Value = %d, %v; want -3, true", v, ok)
	}
	if _, ok := sc.Value(); ok {
		t.Fatal("Value on a word succeeded")
	}
	want := orders.Abbr{Kind: orders.AbbrShip, Index: 17, Tonnage: 12, SubLight: true}
	if a := sc.ClassAbbr(); a != want {
		t.Fatalf("ClassAbbr = %+v; want %+v", a, want)
	}
	if n := sc.Name(); n != "Pioneer Two" {
		t.Fatalf("Name = %q; want %q (a tab ends a name)", n, "Pioneer Two")
	}
	if a := sc.ClassAbbr(); a.Kind != orders.AbbrItem || a.Index != 15 {
		t.Fatalf("ClassAbbr = %+v; want item SG1 (15)", a)
	}
	if a := sc.ClassAbbr(); a.Kind != orders.AbbrSpecies {
		t.Fatalf("ClassAbbr = %+v; want species", a)
	}
	if n := sc.Name(); n != "Foo" {
		t.Fatalf("Name = %q; want %q (a semicolon ends a name)", n, "Foo")
	}
	if sc.Peek() != ';' {
		t.Fatalf("Peek = %q; want the semicolon left unread", sc.Peek())
	}
}

func TestScannerNameLimit(t *testing.T) {
	sc := orders.NewScanner("abcdefghijklmnopqrstuvwxyz0123456789  ,next\n", 0)
	if n := sc.Name(); n != "abcdefghijklmnopqrstuvwxyz01234" {
		t.Errorf("Name = %q; want the first 31 bytes", n)
	}
	if n := sc.Name(); n != "next" {
		t.Errorf("second Name = %q; want %q", n, "next")
	}
}

func TestScannerClassAbbrRejects(t *testing.T) {
	for _, in := range []string{"PLANET x", "DDX", "TR5Q", "Seeker", "x", "#"} {
		if a := orders.NewScanner(in, 0).ClassAbbr(); a.Kind != orders.AbbrUnknown {
			t.Errorf("ClassAbbr(%q) = %+v; want unknown", in, a)
		}
	}
}

func TestNameRef(t *testing.T) {
	tests := []struct {
		in         string
		kind       orders.AbbrKind
		name, bare string
		rest       string
	}{
		{"SP Foo Bar, 5\n", orders.AbbrSpecies, "Foo Bar", "SP Foo Bar", " 5\n"},
		// Not an abbreviation: the word is consumed anyway, so the Name
		// reading is the next argument; the Bare reading is the one a
		// resolver will match.
		{"Seeker, 5\n", orders.AbbrUnknown, "5", "Seeker", ""},
		{"TR1 Seeker\n", orders.AbbrShip, "Seeker", "TR1 Seeker", ""},
		// The readings end at different places when the abbreviation is
		// cut short by a separator.
		{"A,B\n", orders.AbbrUnknown, "B", "A", ""},
	}
	for _, tt := range tests {
		sc := orders.NewScanner(tt.in, 0)
		r := sc.NameRef()
		if r.Abbr.Kind != tt.kind || r.Name != tt.name || r.Bare != tt.bare || sc.Rest() != tt.rest {
			t.Errorf("NameRef(%q) = %+v, rest %q; want kind %d, name %q, bare %q, rest %q",
				tt.in, r, sc.Rest(), tt.kind, tt.name, tt.bare, tt.rest)
		}
		if sc.Pos() != r.NameEnd {
			t.Errorf("NameRef(%q): position %d, want NameEnd %d", tt.in, sc.Pos(), r.NameEnd)
		}
	}
}

func TestFixSeparator(t *testing.T) {
	tests := []struct{ in, want string }{
		// A space before a later ship, planet or species abbreviation.
		{"PL Alpha TR1 Bob\n", "PL Alpha,TR1 Bob\n"},
		// Spaces before digits, the first restored when there are two or four.
		{"TR1 Seeker 7 99 99 99\n", "TR1 Seeker 7,99,99,99\n"},
		{"TR1 Seeker 7 50\n", "TR1 Seeker 7,50\n"},
		{"Seeker 7\n", "Seeker,7\n"},
		// A guess: after the second word when the first is an abbreviation.
		{"PL Alpha Beta\n", "PL Alpha,Beta\n"},
		{"Alpha Beta\n", "Alpha,Beta\n"},
		// Nothing to do.
		{"7 Seeker\n", "7 Seeker\n"},
	}
	for _, tt := range tests {
		sc := orders.NewScanner(tt.in, 0)
		sc.FixSeparator()
		if sc.Line() != tt.want || sc.Pos() != 0 {
			t.Errorf("FixSeparator(%q) = %q at %d; want %q at 0", tt.in, sc.Line(), sc.Pos(), tt.want)
		}
	}
}

const sampleOrders = "From gm@example.com\nSubject: orders\n\n" +
	"; Species 1 orders\n" +
	"MESSAGE SP Bar\nSTART PRE-DEPARTURE in a message is not a section\nzzz\n" +
	"START PRE-DEPARTURE\n" +
	"  Ally SP Foo Bar\n" +
	"Enemy 1\n" +
	"neutral Baz ; comment\n" +
	"\n" +
	"MESSAGE SP Foo\nHello,\n  world.\n ZZZ\n" +
	"Jump TR1 Seeker, 1 2 3\n" +
	"Frobnicate everything\n" +
	"123\n" +
	"Transfer 10 IU PL Alpha, TR1 Seeker\n" +
	"END\n" +
	"START JUMPS\nJump TR1 Seeker, 1 2 3\nEND\n"

func TestParseSection(t *testing.T) {
	o := orders.Parse([]byte(sampleOrders), orders.GrammarFor(orders.SectionPreDeparture))
	if !o.Found {
		t.Fatal("pre-departure section not found")
	}
	var verbs []orders.Verb
	for _, e := range o.Entries {
		verbs = append(verbs, e.Verb)
	}
	wantVerbs := []orders.Verb{orders.Ally, orders.Enemy, orders.Neutral, orders.Message,
		orders.Jump, orders.Undefined, orders.Undefined, orders.Transfer}
	if !slices.Equal(verbs, wantVerbs) {
		t.Fatalf("verbs = %v; want %v", verbs, wantVerbs)
	}
	e := o.Entries
	if e[0].LineNo != 9 || e[0].Line != "  Ally SP Foo Bar\n" {
		t.Errorf("entry 0: line %d %q", e[0].LineNo, e[0].Line)
	}

	if d, ok := e[0].Order.(orders.Declaration); !ok || d.Kind != orders.Ally || d.All || d.Species.Name != "Foo Bar" {
		t.Errorf("ALLY order = %#v", e[0].Order)
	}
	if d, ok := e[1].Order.(orders.Declaration); !ok || d.Kind != orders.Enemy || !d.All {
		t.Errorf("ENEMY order = %#v", e[1].Order)
	}
	if d, ok := e[2].Order.(orders.Declaration); !ok || d.Kind != orders.Neutral || d.Species.Bare != "Baz" {
		t.Errorf("NEUTRAL order = %#v", e[2].Order)
	}
	m, ok := e[3].Order.(orders.MessageOrder)
	if !ok || m.To.Name != "Foo" || m.Unterminated || !slices.Equal(m.Body, []string{"Hello,\n", "  world.\n"}) {
		t.Errorf("MESSAGE order = %#v", e[3].Order)
	}

	// JUMP is not a pre-departure command.
	if ig, ok := errors.AsType[*orders.IgnoredError](e[4].Err); !ok || ig.Log() != "!!! Order ignored:\n!!! Jump TR1 Seeker, 1 2 3\n!!! Invalid pre-departure command.\n" {
		t.Errorf("JUMP entry: err %v", e[4].Err)
	}
	for _, i := range []int{5, 6} {
		if ig, ok := errors.AsType[*orders.IgnoredError](e[i].Err); !ok || ig.Reason != "Unknown or missing command." {
			t.Errorf("entry %d (%q): err %v", i, e[i].Line, e[i].Err)
		}
	}
	// The phase reads a TRANSFER's source and destination from Rest.
	tr, ok := e[7].Order.(orders.TransferOrder)
	if !ok || e[7].Err != nil || tr.Count != 10 || tr.Item != 5 {
		t.Fatalf("TRANSFER entry: order %#v, err %v", e[7].Order, e[7].Err)
	}
	sc := e[7].Scanner()
	sc.SetPos(tr.Rest)
	if l := sc.Location(); l.Coords || l.Name.Name != "Alpha" {
		t.Errorf("TRANSFER source = %+v", l)
	}
}

func TestParseSectionVariants(t *testing.T) {
	// Combat does not tell unknown commands apart from invalid ones.
	o := orders.Parse([]byte("START COMBAT\nfrob\nBuild 1 IU\nEND\n"), orders.GrammarFor(orders.SectionCombat))
	for _, e := range o.Entries {
		if ig, ok := errors.AsType[*orders.IgnoredError](e.Err); !ok || ig.Reason != "Invalid combat command." {
			t.Errorf("combat %q: err %v", e.Line, e.Err)
		}
	}
	// A section the jump phase does not read a MESSAGE body in: the body
	// lines are commands.
	o = orders.Parse([]byte("START JUMPS\nMessage SP x\nMove TR1 A, 1 2 3\nZZZ\n"), orders.GrammarFor(orders.SectionJump))
	var verbs []orders.Verb
	for _, e := range o.Entries {
		verbs = append(verbs, e.Verb)
	}
	if want := []orders.Verb{orders.Message, orders.Move, orders.Zzz}; !slices.Equal(verbs, want) {
		t.Errorf("jump verbs = %v; want %v", verbs, want)
	}
	// No such section.
	if o := orders.Parse([]byte(sampleOrders), orders.GrammarFor(orders.SectionProduction)); o.Found || len(o.Entries) != 0 {
		t.Errorf("production: found %v, %d entries", o.Found, len(o.Entries))
	}
	// An unterminated message runs to the end of the file.
	o = orders.Parse([]byte("START POST-ARRIVAL\nMESSAGE SP x\nhi\nEND\n"), orders.GrammarFor(orders.SectionPostArrival))
	if len(o.Entries) != 1 || !o.Entries[0].Order.(orders.MessageOrder).Unterminated {
		t.Errorf("unterminated message: %+v", o.Entries)
	}
}

func TestGrammarFor(t *testing.T) {
	for _, s := range orders.Sections() {
		g := orders.GrammarFor(s)
		if len(g.Verbs) != len(s.Verbs()) {
			t.Errorf("%s: %d verbs, want %d", s, len(g.Verbs), len(s.Verbs()))
		}
		for v, syn := range g.Verbs {
			if syn.Body != (v == orders.Message) {
				t.Errorf("%s %s: Body = %v", s, v, syn.Body)
			}
		}
	}
	g := orders.GrammarFor(orders.SectionPreDeparture)
	delete(g.Verbs, orders.Ally)
	if _, ok := orders.GrammarFor(orders.SectionPreDeparture).Verbs[orders.Ally]; !ok {
		t.Error("changing one grammar changed another")
	}
}

func TestDispatcher(t *testing.T) {
	o := orders.Parse([]byte(sampleOrders), orders.GrammarFor(orders.SectionPreDeparture))
	var log []string
	d := orders.Dispatcher[*[]string]{
		Handlers: map[orders.Verb]orders.Handler[*[]string]{},
		Rejected: func(l *[]string, e orders.Entry) error {
			*l = append(*l, "rejected "+e.Verb.String())
			return nil
		},
	}
	for _, v := range []orders.Verb{orders.Ally, orders.Enemy, orders.Neutral, orders.Message, orders.Transfer} {
		d.Handlers[v] = func(l *[]string, e orders.Entry) error {
			*l = append(*l, e.Verb.String())
			return nil
		}
	}
	if err := d.Run(&log, o); err != nil {
		t.Fatal(err)
	}
	want := []string{"Ally", "Enemy", "Neutral", "Message", "rejected Jump",
		"rejected Undefined", "rejected Undefined", "Transfer"}
	if !slices.Equal(log, want) {
		t.Errorf("dispatch order = %v; want %v", log, want)
	}

	delete(d.Handlers, orders.Transfer)
	err := d.Run(&log, o)
	if uv, ok := errors.AsType[*orders.UnhandledVerbError](err); !ok || uv.Verb != orders.Transfer {
		t.Errorf("Run without a TRANSFER handler: err %v", err)
	}
}

func TestSplitLongAndCRLFLines(t *testing.T) {
	src := "START PRE-DEPARTURE\r\nAlly " + strings.Repeat("a", 300) + "\r\nEND\r\n"
	o := orders.Parse([]byte(src), orders.GrammarFor(orders.SectionPreDeparture))
	if len(o.Entries) != 1 {
		t.Fatalf("entries = %d; want 1", len(o.Entries))
	}
	// Since v7.5.16 the C engine ends the quoted copy of a cut line with a
	// newline in place of its 255th byte.
	if l := o.Entries[0].Line; len(l) != 255 || l[253] != 'a' || l[254] != '\n' {
		t.Errorf("long line: %d bytes, ends %q; want 255 bytes, 254th 'a', then a newline", len(l), l[len(l)-2:])
	}

	// A last line with no newline is quoted with one.
	src = "START PRE-DEPARTURE\nAlly SP Foo"
	o = orders.Parse([]byte(src), orders.GrammarFor(orders.SectionPreDeparture))
	if len(o.Entries) != 1 {
		t.Fatalf("entries = %d; want 1", len(o.Entries))
	}
	if l := o.Entries[0].Line; l != "Ally SP Foo\n" {
		t.Errorf("last line quoted as %q; want %q", l, "Ally SP Foo\n")
	}
}

// TestLongLineParsedPastLogLimit checks the two views of a line longer than
// 255 bytes: Line, which messages quote, is cut to 255 bytes, but the scanner
// reads the whole line, as the C engine does (#68).
func TestLongLineParsedPastLogLimit(t *testing.T) {
	src := "START PRE-DEPARTURE\nAlly " + strings.Repeat(" ", 300) + "SP Foo\nEND\n"
	o := orders.Parse([]byte(src), orders.GrammarFor(orders.SectionPreDeparture))
	if len(o.Entries) != 1 {
		t.Fatalf("entries = %d; want 1", len(o.Entries))
	}
	e := o.Entries[0]
	if len(e.Line) != 255 {
		t.Errorf("Line is %d bytes; want 255", len(e.Line))
	}
	if ref := e.Scanner().NameRef(); ref.Name != "Foo" {
		t.Errorf("scanner read name %q past byte 255; want Foo", ref.Name)
	}
}

// TestFixSeparatorLeavesCommandLine checks that the comma FixSeparator
// inserts stays in the scanner's copy: Command.Line, which "!!! Order
// ignored" messages quote, keeps the order as written (#68).
func TestFixSeparatorLeavesCommandLine(t *testing.T) {
	src := "START PRODUCTION\n    DEVELOP 20 PL Beta TR2 Barge\nEND\n"
	o := orders.Parse([]byte(src), orders.GrammarFor(orders.SectionProduction))
	if len(o.Entries) != 1 {
		t.Fatalf("entries = %d; want 1", len(o.Entries))
	}
	e := o.Entries[0]
	sc := e.Scanner()
	if _, ok := sc.Value(); !ok {
		t.Fatal("no count")
	}
	sc.FixSeparator()
	if want := "    DEVELOP 20 PL Beta,TR2 Barge\n"; sc.Line() != want {
		t.Errorf("scanner line = %q; want %q", sc.Line(), want)
	}
	if want := "    DEVELOP 20 PL Beta TR2 Barge\n"; e.Line != want {
		t.Errorf("Command.Line = %q; want %q", e.Line, want)
	}
}

// parseOne parses line as the only command of section s.
func parseOne(t *testing.T, s orders.Section, line string) orders.Entry {
	t.Helper()
	o := orders.Parse([]byte("START "+s.String()+"\n"+line+"\nEND\n"), orders.GrammarFor(s))
	if len(o.Entries) != 1 {
		t.Fatalf("%s %q: %d entries; want 1", s, line, len(o.Entries))
	}
	return o.Entries[0]
}

// TestCombatOrders checks the combat, strike and combat-setup production
// parsers against what fhc's combat order loop and do_* commands read from
// each line, including the argument quirks they keep.
func TestCombatOrders(t *testing.T) {
	tests := []struct {
		s      orders.Section
		line   string
		want   orders.Order // nil when the command is rejected outright
		reason string       // the rejection reason, if any
	}{
		{orders.SectionCombat, "BATTLE 16 -21 +23", orders.BattleOrder{X: 16, Y: -21, Z: 23}, ""},
		{orders.SectionCombat, "BATTLE 16 21", nil, "Invalid coordinates in command."},
		{orders.SectionCombat, "SUMMARY please", orders.SummaryOrder{}, ""},
		{orders.SectionCombat, "WITHDRAW 0, 100 50", orders.WithdrawOrder{TransportAge: 0, WarshipAge: 100, FleetPercentage: 50, Set: 3}, ""},
		// The values before the bad one are kept: the C engine applies them.
		{orders.SectionCombat, "WITHDRAW 50 101 10", orders.WithdrawOrder{TransportAge: 50, Set: 1}, "Invalid argument in command."},
		{orders.SectionCombat, "HAVEN 1 2 3", orders.HavenOrder{X: 1, Y: 2, Z: 3, Set: 3}, ""},
		{orders.SectionCombat, "HAVEN 1 2", orders.HavenOrder{X: 1, Y: 2, Set: 2}, "Invalid coordinates in command."},
		{orders.SectionCombat, "ENGAGE 1", orders.EngageOrder{Option: orders.DeepSpaceDefense}, ""},
		// Option 3 names no planet, so a following number is not read.
		{orders.SectionCombat, "ENGAGE 3 5", orders.EngageOrder{Option: orders.DeepSpaceFight}, ""},
		{orders.SectionCombat, "ENGAGE 2 9", orders.EngageOrder{Option: orders.PlanetDefense, Planet: 9}, ""},
		{orders.SectionCombat, "ENGAGE 7 1", orders.EngageOrder{Option: orders.Siege, Planet: 1}, ""},
		{orders.SectionCombat, "ENGAGE 4", nil, "Missing planet argument in ENGAGE order!"},
		{orders.SectionCombat, "ENGAGE 5 10", nil, "Invalid planet argument in ENGAGE order!"},
		{orders.SectionCombat, "ENGAGE 8", nil, "Invalid ENGAGE option!"},
		{orders.SectionCombat, "ENGAGE -1", nil, "Invalid ENGAGE option!"},
		{orders.SectionStrike, "ENGAGE 4 3", orders.EngageOrder{Option: orders.PlanetAttack, Planet: 3}, ""},
		{orders.SectionStrike, "ENGAGE 5 3", nil, "Invalid ENGAGE option for strike phase!"},
		{orders.SectionCombat, "TARGET 4", orders.TargetOrder{Target: 4}, ""},
		{orders.SectionCombat, "TARGET 0", nil, "Invalid TARGET option!"},
		{orders.SectionCombat, "HIDE PL Alpha", nil, "Invalid or missing ship name!"},
		{orders.SectionCombat, "ATTACK 0", orders.AttackOrder{Kind: orders.Attack, All: true}, ""},
		{orders.SectionStrike, "HIJACK 0", orders.AttackOrder{Kind: orders.Hijack, All: true}, ""},
		{orders.SectionCombat, "ATTACK SP Charabon", orders.AttackOrder{Kind: orders.Attack, Name: "Charabon"}, ""},
		{orders.SectionCombat, "ATTACK Charabon", orders.AttackOrder{Kind: orders.Attack, Name: "Charabon"}, ""},
		// A first word that is not SP and is followed by a space is skipped.
		{orders.SectionCombat, "ATTACK The Charabon", orders.AttackOrder{Kind: orders.Attack, Name: "Charabon"}, ""},
		{orders.SectionCombat, "HIJACK SP 12", orders.AttackOrder{Kind: orders.Hijack, Number: 12, HasNumber: true}, ""},
		// A number followed by a letter is not a distorted number; the name
		// starts after it.
		{orders.SectionCombat, "ATTACK SP 12Charabon", orders.AttackOrder{Kind: orders.Attack, Name: "Charabon"}, ""},
		// Without SP a number is not read as a species.
		{orders.SectionCombat, "ATTACK 12", nil, "Invalid species name!"},
		{orders.SectionCombat, "ATTACK SP Bant", nil, "Invalid species name!"},
		{orders.SectionProduction, "HIDE", orders.HideColonyOrder{}, ""},
		{orders.SectionProduction, "AMBUSH 0", orders.SpendOrder{Kind: orders.Ambush}, ""},
		{orders.SectionProduction, "INTERCEPT 250", orders.SpendOrder{Kind: orders.Intercept, Amount: 250}, ""},
		// A negative amount is kept as the last number read.
		{orders.SectionProduction, "AMBUSH -5", orders.SpendOrder{Kind: orders.Ambush, Amount: -5}, "Invalid or missing amount."},
		{orders.SectionProduction, "INTERCEPT all", nil, "Invalid or missing amount."},
	}
	for _, tt := range tests {
		e := parseOne(t, tt.s, tt.line)
		if e.Order != tt.want {
			t.Errorf("%s %q: order %#v; want %#v", tt.s, tt.line, e.Order, tt.want)
		}
		reason := ""
		if ig, ok := errors.AsType[*orders.IgnoredError](e.Err); ok {
			reason = ig.Reason
		} else if e.Err != nil {
			t.Errorf("%s %q: err %v; want an *IgnoredError", tt.s, tt.line, e.Err)
		}
		if reason != tt.reason {
			t.Errorf("%s %q: reason %q; want %q", tt.s, tt.line, reason, tt.reason)
		}
	}
}

func TestCombatHideShip(t *testing.T) {
	e := parseOne(t, orders.SectionCombat, "HIDE TR1 Seeker")
	h, ok := e.Order.(orders.HideShipOrder)
	if !ok || e.Err != nil || h.Ship.Abbr.Kind != orders.AbbrShip || h.Ship.Name != "Seeker" || h.Ship.Bare != "TR1 Seeker" {
		t.Errorf("HIDE order = %#v, err %v", e.Order, e.Err)
	}
}

// parsePD parses a single pre-departure command line.
func parsePD(t *testing.T, line string) orders.Entry {
	t.Helper()
	return parseOne(t, orders.SectionPreDeparture, line)
}

func TestParsePreDeparture(t *testing.T) {
	tests := []struct {
		line   string
		want   orders.Order
		reason string // the IgnoredError reason, if refused
	}{
		// A planet number, or a missing coordinate, as the C engine reads
		// it: get_value stops at the first non-number.
		{"Disband 1 2 3 4", orders.DisbandOrder{Planet: orders.LocationRef{Coords: true, X: 1, Y: 2, Z: 3, PN: 4, N: 4}}, ""},
		{"Disband 1 2", orders.DisbandOrder{Planet: orders.LocationRef{Coords: true, X: 1, Y: 2, N: 2}}, ""},
		// The pool form of REPAIR keeps the previous number for a missing
		// y or z, as the C engine's global does.
		{"Repair 5 6", orders.RepairOrder{Pool: true, X: 5, Y: 6, Z: 6}, ""},
		{"Repair 5 6 7 2", orders.RepairOrder{Pool: true, X: 5, Y: 6, Z: 7, Age: 2, HasAge: true}, ""},
		// MI and MA are taken for IU and AU.
		{"Transfer 3 MI PL A, TR1 B", orders.TransferOrder{Count: 3, Item: 5, Rest: 13}, ""},
		{"Transfer 3 MA PL A, TR1 B", orders.TransferOrder{Count: 3, Item: 6, Rest: 13}, ""},
		{"Transfer x CU PL A", nil, "Invalid item count in TRANSFER command."},
		{"Transfer -1 CU PL A", orders.TransferOrder{Count: -1}, "Invalid item count in TRANSFER command."},
		{"Transfer 1 PL A", orders.TransferOrder{Count: 1}, "Invalid item class!"},
		// Without a count, INSTALL installs IUs and then AUs.
		{"Install PL Home", orders.InstallOrder{All: true, Item: 5, Planet: orders.LocationRef{Name: orders.NameRef{
			Abbr: orders.Abbr{Kind: orders.AbbrPlanet}, Name: "Home", NameEnd: 16, Bare: "PL Home", BareEnd: 16}}}, ""},
		{"Install 2 RM PL Home", orders.InstallOrder{Count: 2}, "Invalid item class!"},
		{"Base PL Home, BA Hub", orders.BaseOrder{Rest: 5}, ""},
		{"Base -2 PL Home", orders.BaseOrder{Count: -2, HasCount: true, Rest: 7}, "Invalid SU count in BASE command."},
		{"Send -2 SP Foo", orders.SendOrder{Count: -2}, "Invalid item count in SEND command."},
		// A misspelled PL is dropped; a word starting with P is the name.
		{"Name 1 2 3 4 PT Nova", orders.NameOrder{Location: orders.LocationRef{Coords: true, X: 1, Y: 2, Z: 3, PN: 4, N: 4}, Name: "Nova"}, ""},
		{"Name 1 2 3 4 Pluto", orders.NameOrder{Location: orders.LocationRef{Coords: true, X: 1, Y: 2, Z: 3, PN: 4, N: 4}, Name: "Pluto"}, ""},
		{"Name 1 2 3 PL Nova", orders.NameOrder{Location: orders.LocationRef{Coords: true, X: 1, Y: 2, Z: 3, N: 3}}, "Invalid coordinates in NAME command."},
	}
	for _, tt := range tests {
		e := parsePD(t, tt.line)
		if !reflect.DeepEqual(e.Order, tt.want) {
			t.Errorf("%q: order = %#v\nwant %#v", tt.line, e.Order, tt.want)
		}
		reason := ""
		if ig, ok := errors.AsType[*orders.IgnoredError](e.Err); ok {
			reason = ig.Reason
		}
		if reason != tt.reason {
			t.Errorf("%q: refused %q; want %q", tt.line, reason, tt.reason)
		}
	}
}

// TestParseShipOrders checks that the orders naming a ship keep both
// readings of its name, for the phase to resolve, and where to read again.
func TestParseShipOrders(t *testing.T) {
	for _, v := range []string{"Deep", "Destroy", "Land", "Orbit", "Scan", "Unload"} {
		e := parsePD(t, v+" TR1 Seeker 3")
		o, ok := e.Order.(orders.ShipOrder)
		if !ok || o.Kind.String() != v || o.Ship.Name != "Seeker 3" || o.Ship.Bare != "TR1 Seeker 3" || o.Fix != len(v) {
			t.Errorf("%s: order = %#v", v, e.Order)
		}
	}
	e := parsePD(t, "Repair  Seeker, 4")
	o, ok := e.Order.(orders.RepairOrder)
	if !ok || o.Pool || o.Ship.Bare != "Seeker" || o.Fix != 8 {
		t.Errorf("REPAIR ship: order = %#v", e.Order)
	}
}

// TestLastValue checks the number each order leaves as the last one read.
func TestLastValue(t *testing.T) {
	tests := []struct {
		line string
		want int
		ok   bool
	}{
		{"Enemy 7", 7, true},
		{"Enemy SP Foo", 0, false},
		{"Base PL A, BA B", 0, true}, // A missing count is 0.
		{"Install PL A", 0, false},
		{"Install 5 IU PL A", 5, true},
		{"Install 5 IU 1 2 3 4", 4, true},
		{"Repair 5 6", 6, true},
		{"Repair TR1 A 3", 0, false}, // The phase reads the count.
		{"Transfer -1 CU", -1, true},
		{"Name 1 2", 2, true},
	}
	for _, tt := range tests {
		vr, isReader := parsePD(t, tt.line).Order.(orders.ValueReader)
		var v int
		var ok bool
		if isReader {
			v, ok = vr.LastValue()
		}
		if v != tt.want || ok != tt.ok {
			t.Errorf("%q: LastValue = %d, %v; want %d, %v", tt.line, v, ok, tt.want, tt.ok)
		}
	}
}

// TestParseJump checks the jump section's parsers: the orders that start with
// a ship keep both readings of its name and where to read again, and VISITED
// takes only coordinates.
func TestParseJump(t *testing.T) {
	for _, v := range []string{"Jump", "Pjump", "Move", "Wormhole"} {
		e := parseOne(t, orders.SectionJump, v+" TR1 Seeker 3, 1 2 3")
		o, ok := e.Order.(orders.ShipOrder)
		if !ok || e.Err != nil || o.Kind.String() != v || o.Ship.Name != "Seeker 3" || o.Ship.Bare != "TR1 Seeker 3" || o.Fix != len(v) {
			t.Errorf("%s: order = %#v, err %v", v, e.Order, e.Err)
		}
	}
	tests := []struct {
		line   string
		want   orders.Order
		reason string
	}{
		{"Visited 1 2 3", orders.VisitedOrder{Location: orders.LocationRef{Coords: true, X: 1, Y: 2, Z: 3, N: 3}}, ""},
		// The phase checks that planet 4 exists at the star.
		{"Visited 1, 2, 3, 4", orders.VisitedOrder{Location: orders.LocationRef{Coords: true, X: 1, Y: 2, Z: 3, PN: 4, N: 4}}, ""},
		{"Visited 1 2", orders.VisitedOrder{Location: orders.LocationRef{Coords: true, X: 1, Y: 2, N: 2}}, "Invalid coordinates in VISITED command."},
		{"Visited PL Home", orders.VisitedOrder{Location: orders.LocationRef{Name: orders.NameRef{
			Abbr: orders.Abbr{Kind: orders.AbbrPlanet}, Name: "Home", NameEnd: 16, Bare: "PL Home", BareEnd: 16}}}, "Invalid coordinates in VISITED command."},
	}
	for _, tt := range tests {
		e := parseOne(t, orders.SectionJump, tt.line)
		if !reflect.DeepEqual(e.Order, tt.want) {
			t.Errorf("%q: order = %#v\nwant %#v", tt.line, e.Order, tt.want)
		}
		reason := ""
		if ig, ok := errors.AsType[*orders.IgnoredError](e.Err); ok {
			reason = ig.Reason
		}
		if reason != tt.reason {
			t.Errorf("%q: refused %q; want %q", tt.line, reason, tt.reason)
		}
	}
	// Every jump verb has a parser.
	for v, syn := range orders.GrammarFor(orders.SectionJump).Verbs {
		if syn.Parse == nil {
			t.Errorf("%s has no parser", v)
		}
	}
}

// TestLastLine checks the line Parse reports as the last one read: the END
// line when the section has one, and otherwise the file's last line, comments
// and blank lines included, ending in a newline.
func TestLastLine(t *testing.T) {
	g := orders.GrammarFor(orders.SectionJump)
	tests := []struct{ src, want string }{
		{"START JUMPS\nVisited 1 2 3\nEND\nSTART PRODUCTION\n", "END\n"},
		{"START PRODUCTION\nEND\n; a comment", "; a comment\n"},
		{"START JUMPS\nVisited 1 2 3\n\n", "\n"},
		{"\n\n", ""}, // Blank lines before the first command are skipped.
	}
	for _, tt := range tests {
		if got := orders.Parse([]byte(tt.src), g).LastLine; got != tt.want {
			t.Errorf("%q: LastLine = %q; want %q", tt.src, got, tt.want)
		}
	}
}

// TestParseProduction checks the production section's parsers: what each
// reads from the line, the refusals the C engine makes on the text alone,
// and the number it leaves as the last one read.
func TestParseProduction(t *testing.T) {
	tr2 := orders.Abbr{Kind: orders.AbbrShip, Index: 17, Tonnage: 2}
	tests := []struct {
		line   string
		want   orders.Order
		reason string
	}{
		{"Production PL The Nest", orders.ProductionOrder{Planet: "The Nest"}, ""},
		// The PL is required, and the planet is matched exactly by the phase.
		{"Production Alpha", orders.ProductionOrder{}, "Invalid planet name in PRODUCTION command."},
		{"Build 4 PD PL Optimus", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Items: true, Count: 4, Item: 1, Rest: 10}}, ""},
		// MI and MA stand for IU and AU; RM cannot be built.
		{"Build 10 MI", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Items: true, Count: 10, Item: 5, Rest: 11}}, ""},
		{"Build 10 MA", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Items: true, Count: 10, Item: 6, Rest: 11}}, ""},
		{"Build 5 RM", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Items: true, Count: 5}}, "Invalid item class."},
		// A negative count is refused by the phase, after the tech check.
		{"Build -3 PD", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Items: true, Count: -3, Item: 1, Rest: 11}}, ""},
		{"Build TR2S Mule, 50", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Rest: 6, Ship: orders.ShipSpec{
			Class: orders.Abbr{Kind: orders.AbbrShip, Index: 17, Tonnage: 2, SubLight: true}, Name: "Mule", Cost: 50, HasCost: true}}}, ""},
		{"Build TR0 Foo", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Rest: 6, Ship: orders.ShipSpec{
			Class: orders.Abbr{Kind: orders.AbbrShip, Index: 17}}}}, "Invalid ship class."},
		{"Build ES", orders.BuildOrder{Kind: orders.Build, Args: orders.BuildArgs{Rest: 6, Ship: orders.ShipSpec{
			Class: orders.Abbr{Kind: orders.AbbrShip, Index: 2, Tonnage: 5}}}}, "Invalid ship name."},
		// CONTINUE looks its ship up in the phase; only items are read.
		{"Continue TR2 Mule", orders.BuildOrder{Kind: orders.Continue, Args: orders.BuildArgs{Rest: 9}}, ""},
		{"Continue 5 IU", orders.BuildOrder{Kind: orders.Continue, Args: orders.BuildArgs{Items: true, Count: 5, Item: 5, Rest: 13}}, ""},
		// IBUILD reads its arguments after resolving the species.
		{"Ibuild SP Alderaan 5 IU", orders.BuildOrder{Kind: orders.Ibuild, Fix: 6, Species: orders.NameRef{
			Abbr: orders.Abbr{Kind: orders.AbbrSpecies}, Name: "Alderaan 5 IU", NameEnd: 24, Bare: "SP Alderaan 5 IU", BareEnd: 24}}, ""},
		{"Develop", orders.DevelopOrder{Rest: 7}, ""},
		{"Develop 30 PL Outpost TR2 Mule", orders.DevelopOrder{Limit: 30, HasLimit: true, More: true, Rest: 10}, ""},
		// A comma is an argument.
		{"Develop 10,", orders.DevelopOrder{Limit: 10, HasLimit: true, More: true, Rest: 10}, ""},
		{"Develop 10 ; note", orders.DevelopOrder{Limit: 10, HasLimit: true, Rest: 10}, ""},
		{"Develop -5", orders.DevelopOrder{Limit: -5, HasLimit: true}, "Invalid spending limit."},
		{"Recycle 0 IU", orders.RecycleOrder{Items: true, Item: 5}, ""},
		{"Recycle 5 ZZ", orders.RecycleOrder{Items: true, Count: 5}, "Invalid item class in RECYCLE command."},
		{"Recycle -1 AU", orders.RecycleOrder{Items: true, Count: -1, Item: 6}, "Invalid item count in RECYCLE command."},
		// MI is not an item here.
		{"Recycle 5 MI", orders.RecycleOrder{Items: true, Count: 5}, "Invalid item class in RECYCLE command."},
		{"Recycle TR2 Mule", orders.RecycleOrder{Ship: orders.NameRef{Abbr: tr2, Name: "Mule", NameEnd: 17, Bare: "TR2 Mule", BareEnd: 17}}, ""},
		{"Research 50 GV", orders.ResearchOrder{Tech: 3, Amount: 50, HasAmount: true}, ""},
		// Players sometimes reverse the arguments.
		{"Research BI 30", orders.ResearchOrder{Tech: 5, Amount: 30, HasAmount: true, Reversed: true}, ""},
		// The phase refuses a missing amount, after checking the tech level.
		{"Research GV", orders.ResearchOrder{Tech: 3, Reversed: true}, ""},
		{"Research -5 ML", orders.ResearchOrder{Tech: 2, Amount: -5, HasAmount: true}, ""},
		{"Research 10 XX", orders.ResearchOrder{Amount: 10, HasAmount: true}, "Invalid or missing technology."},
		{"Shipyard", orders.ShipyardOrder{}, ""},
		{"Estimate SP Bantustan", orders.EstimateOrder{Species: orders.NameRef{
			Abbr: orders.Abbr{Kind: orders.AbbrSpecies}, Name: "Bantustan", NameEnd: 22, Bare: "SP Bantustan", BareEnd: 22}}, ""},
		{"Upgrade TR2 Mule", orders.ShipOrder{Kind: orders.Upgrade, Fix: 7, Ship: orders.NameRef{
			Abbr: tr2, Name: "Mule", NameEnd: 17, Bare: "TR2 Mule", BareEnd: 17}}, ""},
	}
	for _, tt := range tests {
		e := parseOne(t, orders.SectionProduction, tt.line)
		if !reflect.DeepEqual(e.Order, tt.want) {
			t.Errorf("%q: order = %#v\nwant %#v", tt.line, e.Order, tt.want)
		}
		reason := ""
		if ig, ok := errors.AsType[*orders.IgnoredError](e.Err); ok {
			reason = ig.Reason
		} else if e.Err != nil {
			t.Errorf("%q: err %v; want an *IgnoredError", tt.line, e.Err)
		}
		if reason != tt.reason {
			t.Errorf("%q: refused %q; want %q", tt.line, reason, tt.reason)
		}
	}
	values := []struct {
		line string
		want int
		ok   bool
	}{
		{"Build 4 PD", 4, true},
		{"Build CT Small, -5", -5, true},
		{"Build CT Small", 0, false},
		{"Continue TR2 Mule, 30", 0, false}, // The phase reads the amount.
		{"Recycle -1 AU", -1, true},
		{"Research GV 20", 20, true},
		{"Ambush -1", -1, true},
	}
	for _, tt := range values {
		vr, isReader := parseOne(t, orders.SectionProduction, tt.line).Order.(orders.ValueReader)
		var v int
		var ok bool
		if isReader {
			v, ok = vr.LastValue()
		}
		if v != tt.want || ok != tt.ok {
			t.Errorf("%q: LastValue = %d, %v; want %d, %v", tt.line, v, ok, tt.want, tt.ok)
		}
	}
	// Every production verb has a parser.
	for v, syn := range orders.GrammarFor(orders.SectionProduction).Verbs {
		if syn.Parse == nil {
			t.Errorf("%s has no parser", v)
		}
	}
}

// TestParsePostArrival checks the post-arrival section's own parsers: TEACH
// with its arguments either way round, TERRAFORM with and without a count,
// TELESCOPE, the number each leaves as the last one read, and that TECH,
// which the C engine refuses unread, has no parser.
func TestParsePostArrival(t *testing.T) {
	sp := orders.Abbr{Kind: orders.AbbrSpecies}
	pl := orders.Abbr{Kind: orders.AbbrPlanet}
	tests := []struct {
		line   string
		want   orders.Order
		reason string
	}{
		{"Teach GV SP Vogons", orders.TeachOrder{Tech: 3, Species: orders.NameRef{Abbr: sp, Name: "Vogons", NameEnd: 19, Bare: "SP Vogons", BareEnd: 19}}, ""},
		{"Teach BI 12 SP Vogons", orders.TeachOrder{Tech: 5, Level: 12, HasLevel: true, Species: orders.NameRef{Abbr: sp, Name: "Vogons", NameEnd: 22, Bare: "SP Vogons", BareEnd: 22}}, ""},
		// Players sometimes reverse the arguments.
		{"Teach 12 BI SP Vogons", orders.TeachOrder{Tech: 5, Reversed: true, Level: 12, HasLevel: true, Species: orders.NameRef{Abbr: sp, Name: "Vogons", NameEnd: 22, Bare: "SP Vogons", BareEnd: 22}}, ""},
		{"Teach 12 SP Vogons", orders.TeachOrder{Reversed: true, Level: 12, HasLevel: true}, "Invalid or missing technology!"},
		{"Terraform PL Mars", orders.TerraformOrder{Planet: orders.LocationRef{Name: orders.NameRef{Abbr: pl, Name: "Mars", NameEnd: 18, Bare: "PL Mars", BareEnd: 18}}}, ""},
		{"Terraform 6 PL Mars", orders.TerraformOrder{Count: 6, HasCount: true, Planet: orders.LocationRef{Name: orders.NameRef{Abbr: pl, Name: "Mars", NameEnd: 20, Bare: "PL Mars", BareEnd: 20}}}, ""},
		// Coordinates name no colony; the phase refuses them.
		{"Terraform 6 1 2 3 4", orders.TerraformOrder{Count: 6, HasCount: true, Planet: orders.LocationRef{Coords: true, X: 1, Y: 2, Z: 3, PN: 4, N: 4}}, ""},
		{"Telescope BAS Eye", orders.ShipOrder{Kind: orders.Telescope, Fix: 9, Ship: orders.NameRef{
			Abbr: orders.Abbr{Kind: orders.AbbrShip, Index: model.BA, Tonnage: model.ShipTonnage[model.BA], SubLight: true}, Name: "Eye", NameEnd: 18, Bare: "BAS Eye", BareEnd: 18}}, ""},
	}
	for _, tt := range tests {
		e := parseOne(t, orders.SectionPostArrival, tt.line)
		if !reflect.DeepEqual(e.Order, tt.want) {
			t.Errorf("%q: order = %#v\nwant %#v", tt.line, e.Order, tt.want)
		}
		reason := ""
		if ig, ok := errors.AsType[*orders.IgnoredError](e.Err); ok {
			reason = ig.Reason
		} else if e.Err != nil {
			t.Errorf("%q: err %v; want an *IgnoredError", tt.line, e.Err)
		}
		if reason != tt.reason {
			t.Errorf("%q: refused %q; want %q", tt.line, reason, tt.reason)
		}
	}
	values := []struct {
		line string
		want int
		ok   bool
	}{
		{"Teach 12 SP Vogons", 12, true}, // Refused, but the level was read.
		{"Teach GV SP Vogons", 0, false},
		{"Terraform 6 PL Mars", 6, true},
		{"Terraform 6 1 2 3", 3, true},
		{"Terraform PL Mars", 0, false},
	}
	for _, tt := range values {
		vr, isReader := parseOne(t, orders.SectionPostArrival, tt.line).Order.(orders.ValueReader)
		var v int
		var ok bool
		if isReader {
			v, ok = vr.LastValue()
		}
		if v != tt.want || ok != tt.ok {
			t.Errorf("%q: LastValue = %d, %v; want %d, %v", tt.line, v, ok, tt.want, tt.ok)
		}
	}
	for v, syn := range orders.GrammarFor(orders.SectionPostArrival).Verbs {
		if (syn.Parse == nil) != (v == orders.Tech || v == orders.Auto) {
			t.Errorf("%s: has parser %v", v, syn.Parse != nil)
		}
	}
}
