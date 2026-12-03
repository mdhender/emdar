package engine_test

import (
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/engine/orders"
)

func TestPhaseStateSectionOrders(t *testing.T) {
	st := &engine.PhaseState{Orders: engine.Orders{
		1: []byte("START PRODUCTION\nPRODUCTION PL Optimus\nBUILD 20 IU\nEND\n"),
	}}
	g := orders.GrammarFor(orders.SectionProduction)
	o := st.SectionOrders(1, g)
	if !o.Found || len(o.Entries) != 2 || o.Entries[0].Verb != orders.Production || o.Entries[1].Verb != orders.Build {
		t.Errorf("species 1: %+v", o)
	}
	if o := st.SectionOrders(2, g); o.Found || len(o.Entries) != 0 {
		t.Errorf("species 2 has no orders, got %+v", o)
	}
}
