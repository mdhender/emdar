package engine

import (
	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

// The C engine matches the names in orders against the game's names
// allowing minor spelling errors. These are its rules.

// upperASCII returns s with ASCII letters in upper case and every other
// byte unchanged.
func upperASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}

// agrepScore returns how closely unknown matches correct: 10000 if they are
// identical, otherwise the number of matching characters, allowing for
// transposed, extra and missing characters, less the excess characters of
// either string. A score is never higher than the length of correct.
// fhc: agrep_score.
func agrepScore(correct, unknown string) int {
	if correct == unknown {
		return 10000
	}
	at := func(s string, i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	score := 0
	p1, p2 := 0, 0
	for {
		c1 := at(correct, p1)
		p1++
		if c1 == 0 {
			score -= len(unknown) - p2
			break
		}
		c2 := at(unknown, p2)
		p2++
		if c2 == 0 {
			score -= len(correct) - p1
			break
		}
		switch {
		case c1 == c2:
			score++
		case c1 == at(unknown, p2) && c2 == at(correct, p1):
			// Transposed.
			score += 2
			p1++
			p2++
		case c1 == at(unknown, p2):
			// Extra character.
			score++
			p2++
		case c2 == at(correct, p1):
			// Missing character.
			score++
			p1++
		}
	}
	return score
}

// closeEnough reports whether a best match scoring best, with the next best
// scoring next, is accepted for a correct name of length n.
func closeEnough(best, next, n int) bool {
	return best >= n-(n/7+1) && best != next
}

// findShip returns the species' ship that ref names, or nil. The class
// abbreviation may be left out, and a name with five or more letters may
// have small spelling errors as long as it matches one ship better than any
// other. Each pass tries the name after the abbreviation first and then,
// unless the abbreviation is a ship class, the whole reference.
// fhc: get_ship (without correct_spelling_required, which no caller sets).
func findShip(sp *model.Species, ref orders.NameRef) *model.Ship {
	names := []string{upperASCII(ref.Name)}
	if ref.Abbr.Kind != orders.AbbrShip {
		names = append(names, upperASCII(ref.Bare))
	} else {
		names = append(names, names[0])
	}

	for _, name := range names {
		for _, sh := range sp.Ships {
			if sh.PN != 99 && upperASCII(sh.Name) == name {
				return sh
			}
		}
	}

	for _, name := range names {
		var best *model.Ship
		bestScore, nextScore := -9999, -9999
		for _, sh := range sp.Ships {
			if sh.PN == 99 {
				continue
			}
			if n := agrepScore(upperASCII(sh.Name), name); n > bestScore {
				best, bestScore = sh, n
			} else if n > nextScore {
				nextScore = n
			}
		}
		if best == nil {
			return nil
		}
		if n := len(best.Name); n >= 5 && closeEnough(bestScore, nextScore, n) {
			return best
		}
	}
	return nil
}
