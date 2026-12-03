package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeFile writes body to a file with the given name in a temporary
// directory and returns its path.
func writeFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadSpeciesText(t *testing.T) {
	// Comments, indentation, runs of spaces, tabs, a CR line ending,
	// characters the C engine replaces with spaces, keys in any order, and a
	// last line with no newline.
	cfg := "# comment\n" +
		"species\n" +
		" name Alderaan  # trailing comment\n" +
		"govtname His    Majesty\n" +
		"\tgovttype\tDegenerated, Monarchy\r\n" +
		"  ml   10\n gv 1\nls 2\n    bi               3\n" +
		"email a<b>@example.com\n" +
		"\n" +
		"  species # second\n" +
		"bi 4\nml 5\ngv 6\nls 7\n" +
		"homeworld Baar'u'bomba\n" +
		"name Doop'ov-aci"
	got, err := ReadSpecies(writeFile(t, "species.cfg", cfg))
	if err != nil {
		t.Fatal(err)
	}
	want := []*SpeciesConfig{
		{Name: "Alderaan", GovtName: "His Majesty", GovtType: "Degenerated Monarchy", Email: "a b @example.com", ML: 10, GV: 1, LS: 2, BI: 3},
		{Name: "Doop'ov-aci", Homeworld: "Baar'u'bomba", ML: 5, GV: 6, LS: 7, BI: 4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\n%+v\nwant\n%+v\n%+v", *got[0], *got[1], *want[0], *want[1])
	}
}

func TestReadSpeciesTextErrors(t *testing.T) {
	for _, tc := range []struct{ cfg, want string }{
		{"name Early\n", "2: key name: found key outside of section"},
		{"species\ncolor red\n", "3: key color: unknown key"},
		{"species\nml 16\n", "3: key ml: value must be between 1 and 15"},
		{"species\nbi 0\n", "3: key bi: value must be between 1 and 15"},
	} {
		// The line numbers count from 1 and the first line is a comment.
		_, err := ReadSpecies(writeFile(t, "species.cfg", "# header\n"+tc.cfg))
		if err == nil || err.Error() != tc.want {
			t.Errorf("%q: error %v, want %q", tc.cfg, err, tc.want)
		}
	}
}

func TestReadSpeciesJSON(t *testing.T) {
	// Keys match without regard to case and the first match wins; values of
	// the wrong type or out of range are ignored; numbers are truncated.
	cfg := `[{
		"Name": "Alderaan", "name": "Second",
		"homeworld": 7,
		"govt-name": "His Majesty", "govt-type": "Monarchy",
		"tech-ml": 10, "tech-gv": 100, "tech-bi": 3.9,
		"x-bridges": true, "x-econ-units": 500, "x-ship-yards": 100,
		"x-tech-ma": 20, "x-tech-mi": 30, "x-tech-gv": 1000, "x-tech-ls": 40, "x-tech-bi": 50, "x-tech-ml": 60
	}, {
		"name": "Bantustan", "tech-ml": 4, "tech-ls": 9,
		"x-ma-base": 700, "x-mi-base": 800
	}]`
	got, err := ReadSpecies(writeFile(t, "species.json", cfg))
	if err != nil {
		t.Fatal(err)
	}
	want := []*SpeciesConfig{
		{Name: "Alderaan", GovtName: "His Majesty", GovtType: "Monarchy", ML: 10, BI: 3,
			Experimental: Experimental{MakeBridges: true, EconUnits: 500, TechMA: 20, TechMI: 30, TechLS: 40, TechBI: 50, TechML: 60}},
		// The C engine's quirks: tech-ls sets ML, and x-mi-base sets the
		// manufacturing base as well.
		{Name: "Bantustan", ML: 9, Experimental: Experimental{MIBase: 800, MABase: 800}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\n%+v\nwant\n%+v\n%+v", *got[0], *got[1], *want[0], *want[1])
	}
}

func TestReadSpeciesJSONErrors(t *testing.T) {
	for _, tc := range []struct{ cfg, want string }{
		{`[]`, "contains no data"},
		{`{"name": "x"}`, "does not contain an array"},
		{`[1]`, "array must contain only objects"},
		{`[` + strings.Repeat(`{},`, MaxSpecies) + `{}]`, "too many species"},
	} {
		_, err := ReadSpecies(writeFile(t, "species.json", tc.cfg))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%.20q: error %v, want %q", tc.cfg, err, tc.want)
		}
	}
	if _, err := ReadSpecies("/nonexistent/species.cfg"); err == nil {
		t.Error("a missing file read without error")
	}
}
