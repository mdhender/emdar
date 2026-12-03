package orders

// Section identifies one "START <section>" ... "END" block of an order file.
// Each turn phase that takes orders reads one section.
type Section int

// The order sections. SectionStrike is the combat section the C engine reads when
// it runs combat in strike mode ("START STRIKES").
const (
	SectionCombat Section = iota
	SectionStrike
	SectionPreDeparture
	SectionJump
	SectionProduction
	SectionPostArrival
)

// Sections returns every order section, in turn order.
func Sections() []Section {
	return []Section{SectionCombat, SectionStrike, SectionPreDeparture, SectionJump, SectionProduction, SectionPostArrival}
}

// String returns the section's name as written on its START line.
func (s Section) String() string {
	switch s {
	case SectionCombat:
		return "COMBAT"
	case SectionStrike:
		return "STRIKES"
	case SectionPreDeparture:
		return "PRE-DEPARTURE"
	case SectionJump:
		return "JUMPS"
	case SectionProduction:
		return "PRODUCTION"
	case SectionPostArrival:
		return "POST-ARRIVAL"
	}
	return "UNKNOWN"
}

// keyword returns the three letters that identify the section on a START
// line; the C engine compares only these.
func (s Section) keyword() string {
	return s.String()[:3]
}

// Verbs returns the verbs the section accepts, as listed in the phase's
// order loop in the C engine. END, which closes the section, is not listed.
func (s Section) Verbs() []Verb {
	switch s {
	case SectionCombat, SectionStrike:
		return []Verb{Attack, Battle, Engage, Haven, Hide, Hijack, Summary, Target, Withdraw}
	case SectionPreDeparture:
		return []Verb{Ally, Base, Deep, Destroy, Disband, Enemy, Install, Land, Message,
			Name, Neutral, Orbit, Repair, Scan, Send, Transfer, Unload}
	case SectionJump:
		return []Verb{Jump, Move, Pjump, Visited, Wormhole}
	case SectionProduction:
		return []Verb{Ally, Ambush, Build, Continue, Develop, Enemy, Estimate, Hide,
			Ibuild, Icontinue, Intercept, Neutral, Production, Recycle, Research,
			Shipyard, Upgrade}
	case SectionPostArrival:
		return []Verb{Ally, Auto, Deep, Destroy, Enemy, Land, Message, Name, Neutral,
			Orbit, Repair, Scan, Send, Teach, Tech, Transfer, Telescope, Terraform}
	}
	return nil
}

// InvalidReason is the reason the C engine logs for a recognized command the
// section does not accept.
func (s Section) InvalidReason() string {
	switch s {
	case SectionCombat, SectionStrike:
		return "Invalid combat command."
	case SectionPreDeparture:
		return "Invalid pre-departure command."
	case SectionJump:
		return "Invalid jump command."
	case SectionProduction:
		return "Invalid production command."
	case SectionPostArrival:
		return "Invalid post-arrival command."
	}
	return "Invalid command."
}

// UnknownReason is the reason the C engine logs for a line whose command
// word is missing or not recognized. The combat loop does not tell these
// apart from invalid commands.
func (s Section) UnknownReason() string {
	if s == SectionCombat || s == SectionStrike {
		return s.InvalidReason()
	}
	return "Unknown or missing command."
}

// messageSkipStopsAtUnknown reports whether, while searching for the START
// line, the section's search stops skipping a MESSAGE body at the first line
// that is not a command. The C production phase's search loop does; the
// others skip to the ZZZ line.
func (s Section) messageSkipStopsAtUnknown() bool {
	return s == SectionProduction
}
