package engine

import (
	"fmt"

	"github.com/mdhender/emdar/internal/model"
)

// logWrapper is the C engine's log line buffer (log_char in log.c). It
// collects characters into a line and hands each finished line to write.
// A line that runs past 77 columns is broken at its last space when the next
// space or newline arrives, and continues on a new line indented two spaces
// more than the leading spaces of the line it broke.
type logWrapper struct {
	line        [128]byte
	pos         int
	indent      int
	startOfLine bool
	write       func([]byte)
}

// str adds each byte of s.
func (l *logWrapper) str(s string) {
	for i := 0; i < len(s); i++ {
		l.char(s[i])
	}
}

// char adds one byte.
func (l *logWrapper) char(c byte) {
	if (c == ' ' || c == '\n') && l.pos > 77 {
		// Break the line at the closest preceding space.
		at := l.pos - 1
		for l.line[at] != ' ' {
			at--
		}
		after := l.line[at+1]
		l.line[at] = '\n'
		l.line[at+1] = 0
		l.flush()
		l.line[at+1] = after
		// Copy the overflow word to the start of the next line.
		l.line[l.pos] = 0
		l.pos = l.indent + 2
		for i := 0; i < l.pos; i++ {
			l.line[i] = ' '
		}
		src, dst := at+1, l.pos
		for l.line[src] != 0 {
			l.line[dst] = l.line[src]
			dst++
			src++
		}
		l.line[dst] = 0
		l.pos = dst
		if c == ' ' {
			l.line[l.pos] = ' '
			l.pos++
			return
		}
	}

	if c == '\n' {
		l.line[l.pos] = '\n'
		l.line[l.pos+1] = 0
		l.flush()
		l.pos = 0
		l.indent = 0
		l.startOfLine = true
		return
	}

	l.line[l.pos] = c
	l.pos++
	if l.startOfLine && c == ' ' {
		l.indent++
	} else {
		l.startOfLine = false
	}
}

// flush writes the line up to its terminating NUL.
func (l *logWrapper) flush() {
	n := 0
	for n < len(l.line) && l.line[n] != 0 {
		n++
	}
	l.write(l.line[:n])
}

// shipName returns a ship's full name, as ship_name in the C engine writes
// it: class, name, and unless truncate is set, age and where the ship is. A
// field-distorted ship in space shows only its class, unless ignoreFD is
// set.
func shipName(ship *model.Ship, truncate, ignoreFD bool) string {
	distorted := ship.ItemQuantity[model.FD] == ship.Tonnage && ship.Status != model.OnSurface && !ignoreFD

	var name string
	switch {
	case distorted && ship.Class == model.TR:
		name = fmt.Sprintf("%s%d ???", model.ShipAbbr[ship.Class], ship.Tonnage)
	case distorted && ship.Class == model.BA:
		name = "BAS ???"
	case distorted:
		name = fmt.Sprintf("%s ???", model.ShipAbbr[ship.Class])
	case ship.Class == model.TR:
		name = fmt.Sprintf("%s%d%s %s", model.ShipAbbr[ship.Class], ship.Tonnage, model.ShipType[ship.ShipType], ship.Name)
	default:
		name = fmt.Sprintf("%s%s %s", model.ShipAbbr[ship.Class], model.ShipType[ship.ShipType], ship.Name)
	}
	if truncate {
		return name
	}

	name += " ("
	if !distorted && ship.Status != model.UnderConstruction {
		name += fmt.Sprintf("A%d,", max(ship.Age, 0))
	}
	switch ship.Status {
	case model.UnderConstruction:
		name += "C"
	case model.InOrbit:
		name += fmt.Sprintf("O%d", ship.PN)
	case model.OnSurface:
		name += fmt.Sprintf("L%d", ship.PN)
	case model.InDeepSpace:
		name += "D"
	case model.ForcedJump:
		name += "FJ"
	case model.JumpedInCombat:
		name += "WD"
	default:
		name += "***???***"
	}
	if ship.ShipType == model.Starbase {
		name += fmt.Sprintf(",%d tons", 10000*ship.Tonnage)
	}
	return name + ")"
}

// distortedNumber returns the number other species see for a species that
// uses field distortion. It depends on the species' life-support level at
// the start of the turn; a species number not in the game counts as level 0.
func distortedNumber(w *model.World, speciesNumber int) int {
	ls := 0
	if sp := w.SpeciesByNumber(speciesNumber); sp != nil {
		ls = sp.InitTechLevel[model.LS]
	}
	i := speciesNumber & 0x000F
	j := (speciesNumber >> 4) & 0x000F
	return (ls%5+3)*(4*i+j) + (ls%11 + 7)
}
