package engine

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/mdhender/emdar/internal/model"
)

// UpdateSpecies applies a gamemaster's edit of one species to the game and
// returns a line describing each change. args are the arguments of `fh
// update species`: the species number, then pairs of a field and its new
// value. The fields are the tech levels (mi ma ml gv ls bi), banked
// economic units (eu), the original economic base of the home planet (hp),
// and the government type (govt-type).
// fhc: updateSpecies.
func (e *Engine) UpdateSpecies(ctx context.Context, args []string) ([]string, error) {
	w, err := e.LoadWorld(ctx)
	if err != nil {
		return nil, err
	}
	changes, err := UpdateSpecies(w, args)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, nil
	}
	return changes, e.IngestWorld(ctx, w)
}

// UpdateSpecies applies the edit UpdateSpecies describes to w in memory.
func UpdateSpecies(w *model.World, args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, errors.New("missing species number")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > w.Galaxy.NumSpecies {
		return nil, fmt.Errorf("invalid species number '%s'", args[0])
	}
	sp := w.SpeciesByNumber(n)
	if sp == nil {
		return nil, fmt.Errorf("species %d is not in the game", n)
	}
	techs := map[string]int{"mi": model.MI, "ma": model.MA, "ml": model.ML, "gv": model.GV, "ls": model.LS, "bi": model.BI}
	var changes []string
	for rest := args[1:]; len(rest) > 0; rest = rest[2:] {
		field := rest[0]
		if len(rest) < 2 || rest[1] == "" {
			return nil, fmt.Errorf("missing value for %s", field)
		}
		value := rest[1]
		if field == "govt-type" {
			if len(value) > 31 {
				return nil, errors.New("invalid government type")
			}
			changes = append(changes, fmt.Sprintf("govt-type from %q to %q", sp.GovtType, value))
			sp.GovtType = value
			continue
		}
		v, err := strconv.Atoi(value)
		if err != nil || v < 0 {
			return nil, fmt.Errorf("invalid value '%s' for %s", value, field)
		}
		var dst *int
		if i, ok := techs[field]; ok {
			dst = &sp.TechLevel[i]
		} else if field == "eu" {
			dst = &sp.EconUnits
		} else if field == "hp" {
			dst = &sp.HpOriginalBase
		} else {
			return nil, fmt.Errorf("unknown field '%s'", field)
		}
		changes = append(changes, fmt.Sprintf("%s from %4d to %4d", field, *dst, v))
		*dst = v
	}
	return changes, nil
}
