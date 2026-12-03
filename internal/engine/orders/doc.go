// Package orders parses Far Horizons order files for the fh engine.
//
// The C engine reads an order file lazily while it executes a phase: each
// phase reopens the file, searches for its "START <section>" line, and then
// pulls one command at a time, tokenizing arguments as each do_* routine
// needs them. This package splits that into two steps:
//
//  1. Parse reads one section of a species' orders into a list of Entries,
//     one per command line, each tagged with its Verb. The section's Grammar
//     says which verbs it accepts, which verbs carry a body of following
//     lines (MESSAGE ... ZZZ), and, for verbs that have one, how to parse the
//     arguments into a typed Order.
//  2. A phase runs the entries in order through a Dispatcher, which calls the
//     handler registered for each verb, and an error handler for entries the
//     parser rejected.
//
// Parsing is stateless: it needs only the order text, so it can also check
// orders that players submit. Anything that depends on game state, such as
// matching a ship or species name (which the C engine does with a spelling-
// tolerant search), is left to the phase that executes the order; the
// parser records the name as written (see NameRef).
//
// The tokenizer follows fhc's command parser (internal/game/command.go)
// exactly, quirks included, because during the port fh's reports must match
// fhc's byte for byte, and the "!!! Order ignored" lines quote the order line
// as the C engine read it.
//
// The package holds no mutable package-level state.
package orders
