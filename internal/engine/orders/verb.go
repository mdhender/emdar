package orders

// Verb identifies an order command. The values follow the C engine's command
// list (command_abbr in internal/game/tables.go).
type Verb int

// The order verbs, in the C engine's order. Undefined is the verb of a line
// whose command word is missing or not recognized.
const (
	Undefined Verb = iota
	Ally
	Ambush
	Attack
	Auto
	Base
	Battle
	Build
	Continue
	Deep
	Destroy
	Develop
	Disband
	End
	Enemy
	Engage
	Estimate
	Haven
	Hide
	Hijack
	Ibuild
	Icontinue
	Install
	Intercept
	Jump
	Land
	Message
	Move
	Name
	Neutral
	Orbit
	Pjump
	Production
	Recycle
	Repair
	Research
	Scan
	Send
	Shipyard
	Start
	Summary
	Surrender
	Target
	Teach
	Tech
	Telescope
	Terraform
	Transfer
	Unload
	Upgrade
	Visited
	Withdraw
	Wormhole
	Zzz
	numVerbs
)

// verbNames holds each verb's display name and the three-letter abbreviation
// its command word is recognized by.
var verbNames = [numVerbs]struct{ name, abbr string }{
	{"Undefined", "   "}, {"Ally", "ALL"}, {"Ambush", "AMB"}, {"Attack", "ATT"},
	{"Auto", "AUT"}, {"Base", "BAS"}, {"Battle", "BAT"}, {"Build", "BUI"},
	{"Continue", "CON"}, {"Deep", "DEE"}, {"Destroy", "DES"}, {"Develop", "DEV"},
	{"Disband", "DIS"}, {"End", "END"}, {"Enemy", "ENE"}, {"Engage", "ENG"},
	{"Estimate", "EST"}, {"Haven", "HAV"}, {"Hide", "HID"}, {"Hijack", "HIJ"},
	{"Ibuild", "IBU"}, {"Icontinue", "ICO"}, {"Install", "INS"}, {"Intercept", "INT"},
	{"Jump", "JUM"}, {"Land", "LAN"}, {"Message", "MES"}, {"Move", "MOV"},
	{"Name", "NAM"}, {"Neutral", "NEU"}, {"Orbit", "ORB"}, {"Pjump", "PJU"},
	{"Production", "PRO"}, {"Recycle", "REC"}, {"Repair", "REP"}, {"Research", "RES"},
	{"Scan", "SCA"}, {"Send", "SEN"}, {"Shipyard", "SHI"}, {"Start", "STA"},
	{"Summary", "SUM"}, {"Surrender", "SUR"}, {"Target", "TAR"}, {"Teach", "TEA"},
	{"Tech", "TEC"}, {"Telescope", "TEL"}, {"Terraform", "TER"}, {"Transfer", "TRA"},
	{"Unload", "UNL"}, {"Upgrade", "UPG"}, {"Visited", "VIS"}, {"Withdraw", "WIT"},
	{"Wormhole", "WOR"}, {"ZZZ", "ZZZ"},
}

// String returns the verb's display name, as the C engine's command_name
// table spells it (for example "Transfer").
func (v Verb) String() string {
	if v < 0 || v >= numVerbs {
		return "Undefined"
	}
	return verbNames[v].name
}

// Abbr returns the three upper-case letters that identify the verb's
// command word.
func (v Verb) Abbr() string {
	if v < 0 || v >= numVerbs {
		return verbNames[Undefined].abbr
	}
	return verbNames[v].abbr
}

// lookupVerb returns the verb whose abbreviation is abbr, or Undefined.
func lookupVerb(abbr string) Verb {
	for v := Ally; v < numVerbs; v++ {
		if verbNames[v].abbr == abbr {
			return v
		}
	}
	return Undefined
}
