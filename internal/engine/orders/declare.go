package orders

// Declaration is an ALLY, ENEMY or NEUTRAL order: a change in how the
// species treats another species, or every species.
//
//	ALLY SP name
//	ENEMY SP name    or    ENEMY n
//	NEUTRAL SP name  or    NEUTRAL n
//
// For ENEMY and NEUTRAL any number, in place of a name, means every species.
type Declaration struct {
	Kind Verb // Ally, Enemy or Neutral
	// All is set when the order names every species; Number is the number
	// written in place of the name.
	All    bool
	Number int
	// Species names the other species when All is not set. The "SP" is
	// optional, so resolve it with the species names in the game.
	Species NameRef
}

// Verb returns the order's verb.
func (d Declaration) Verb() Verb { return d.Kind }

// LastValue returns the number written in place of a name.
func (d Declaration) LastValue() (int, bool) { return d.Number, d.All }

// parseAlly parses an ALLY order.
// fhc: do_ALLY_command.
func parseAlly(c Command) (Order, error) {
	return Declaration{Kind: Ally, Species: c.Scanner().NameRef()}, nil
}

// parseDeclaration returns the parser for an ENEMY or NEUTRAL order.
// fhc: do_ENEMY_command, do_NEUTRAL_command.
func parseDeclaration(v Verb) ParseFunc {
	return func(c Command) (Order, error) {
		sc := c.Scanner()
		if n, ok := sc.Value(); ok {
			return Declaration{Kind: v, All: true, Number: n}, nil
		}
		return Declaration{Kind: v, Species: sc.NameRef()}, nil
	}
}
