package orders

// The post-arrival section's own orders: TEACH, TELESCOPE and TERRAFORM.
// The rest of the section's verbs share the pre-departure parsers (DEEP,
// DESTROY, LAND, NAME, ORBIT, REPAIR, SCAN, SEND, TRANSFER) and declare.go
// and message.go (ALLY, ENEMY, NEUTRAL, MESSAGE). AUTO takes no arguments.
// TECH has no parser: the C engine's call to do_TECH_command is commented
// out, so the phase refuses every TECH order without reading it.

// TeachOrder is a TEACH order: give another species knowledge of one of the
// species' technologies, up to a level.
//
//	TEACH tech [level] SP name
//	TEACH [level] tech SP name
type TeachOrder struct {
	Tech int
	// Reversed is set when the level came before the technology. The C
	// engine then caps the level by the species' mining level, because it
	// has not read the technology yet.
	Reversed bool
	// Level is the highest level to teach, if HasLevel is set.
	Level    int
	HasLevel bool
	// Species names the species to teach. The "SP" is optional.
	Species NameRef
}

// Verb returns Teach.
func (TeachOrder) Verb() Verb { return Teach }

// LastValue returns the level.
func (o TeachOrder) LastValue() (int, bool) { return o.Level, o.HasLevel }

// parseTeach parses a TEACH order.
// fhc: do_TEACH_command, up to get_species_name.
func parseTeach(c Command) (Order, error) {
	sc := c.Scanner()
	var o TeachOrder
	start := sc.Pos()
	if a := sc.ClassAbbr(); a.Kind == AbbrTech {
		o.Tech = a.Index
	} else {
		o.Reversed = true
		sc.SetPos(start)
	}
	o.Level, o.HasLevel = sc.Value()
	if o.Reversed {
		a := sc.ClassAbbr()
		if a.Kind != AbbrTech {
			return o, ignored(c, "Invalid or missing technology!")
		}
		o.Tech = a.Index
	}
	o.Species = sc.NameRef()
	return o, nil
}

// TerraformOrder is a TERRAFORM order: use terraforming plants to make a
// colony's planet more like the home planet.
//
//	TERRAFORM [count] PL name
//
// A missing or zero count uses every plant the colony has.
type TerraformOrder struct {
	Count    int
	HasCount bool
	Planet   LocationRef
}

// Verb returns Terraform.
func (TerraformOrder) Verb() Verb { return Terraform }

// LastValue returns the last number the order read.
func (o TerraformOrder) LastValue() (int, bool) {
	if v, ok := o.Planet.LastValue(); ok {
		return v, true
	}
	return o.Count, o.HasCount
}

// parseTerraform parses a TERRAFORM order.
// fhc: do_TERRAFORM_command, up to get_location.
func parseTerraform(c Command) (Order, error) {
	sc := c.Scanner()
	var o TerraformOrder
	o.Count, o.HasCount = sc.Value()
	o.Planet = sc.Location()
	return o, nil
}
