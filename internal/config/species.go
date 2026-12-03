// Package config reads the gamemaster's configuration files.
package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// MaxSpecies is the most species a configuration file may hold.
const MaxSpecies = 100

// SpeciesConfig is one species a gamemaster adds to a game: its names, its
// starting tech levels, and optional experimental overrides.
type SpeciesConfig struct {
	Email     string
	Name      string
	Homeworld string
	GovtName  string
	GovtType  string
	ML        int
	GV        int
	LS        int
	BI        int
	// Experimental holds values that raise the species' starting state above
	// the normal one. Only the JSON format sets them.
	Experimental Experimental
}

// Experimental holds the experimental overrides of a species. A zero value
// leaves the normal starting value alone.
type Experimental struct {
	EconUnits   int
	MakeBridges bool
	MABase      int
	MIBase      int
	ShipYards   int
	TechBI      int
	TechGV      int
	TechLS      int
	TechMA      int
	TechMI      int
	TechML      int
}

// ReadSpecies reads a species configuration file the way fhc's `create
// species` does. A file whose name ends in ".json" holds a JSON array of
// objects; any other file holds the key-value text format of the C engine's
// examples/species.cfg.
func ReadSpecies(name string) ([]*SpeciesConfig, error) {
	if strings.HasSuffix(name, ".json") {
		return readSpeciesJSON(name)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readSpeciesText(f)
}

// readSpeciesText reads the text format: lines of "key value", where the
// key "species" starts a new species and "#" starts a comment.
func readSpeciesText(r io.Reader) ([]*SpeciesConfig, error) {
	var out []*SpeciesConfig
	var curr *SpeciesConfig
	br := bufio.NewReader(r)
	for line := 1; ; line++ {
		key, value, hasValue, ok := readConfigLine(br)
		if !ok {
			return out, nil
		}
		tech := func(dst *int) error {
			v := 0
			if hasValue {
				v = atoi(value)
				if v < 1 || 15 < v {
					return fmt.Errorf("%d: key %s: value must be between 1 and 15", line, key)
				}
			}
			*dst = v
			return nil
		}
		var err error
		switch {
		case key == "":
		case key == "species":
			curr = &SpeciesConfig{}
			out = append(out, curr)
		case curr == nil:
			err = fmt.Errorf("%d: key %s: found key outside of section", line, key)
		case key == "bi":
			err = tech(&curr.BI)
		case key == "gv":
			err = tech(&curr.GV)
		case key == "ls":
			err = tech(&curr.LS)
		case key == "ml":
			err = tech(&curr.ML)
		case key == "email":
			curr.Email = value
		case key == "govtname":
			curr.GovtName = value
		case key == "govttype":
			curr.GovtType = value
		case key == "homeworld":
			curr.Homeworld = value
		case key == "name":
			curr.Name = value
		default:
			err = fmt.Errorf("%d: key %s: unknown key", line, key)
		}
		if err != nil {
			return nil, err
		}
		if len(out) > MaxSpecies {
			return nil, fmt.Errorf("too many species (expect 0..%d)", MaxSpecies)
		}
	}
}

// readConfigLine reads one line of the text format and splits it at its
// first space into key and value. Characters that are not printable ASCII,
// and the characters " \ & < > ! and comma, become spaces; leading and
// trailing spaces are dropped and runs of spaces become one. A "#" ends the
// line. At most 126 characters of a line are kept. ok is false at the end of
// the input.
func readConfigLine(br *bufio.Reader) (key, value string, hasValue, ok bool) {
	const maxLen = 126
	var buf []byte
	c, err := br.ReadByte()
	if err != nil {
		return "", "", false, false
	}
	for ; err == nil && c != '#' && c != '\n'; c, err = br.ReadByte() {
		if c < 33 || c > 126 || strings.IndexByte("\"\\&<>!,", c) >= 0 {
			c = ' '
		}
		if c == ' ' && (len(buf) == 0 || buf[len(buf)-1] == ' ') {
			continue
		}
		if len(buf) < maxLen {
			buf = append(buf, c)
		}
	}
	for err == nil && c != '\n' {
		c, err = br.ReadByte()
	}
	line := strings.TrimRight(string(buf), " ")
	key, value, hasValue = strings.Cut(line, " ")
	return key, value, hasValue, true
}

// atoi converts like C's atoi: leading spaces, an optional sign, then
// digits up to the first non-digit; 0 when there are none.
func atoi(s string) int {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	sign := 1
	if s != "" && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	n := 0
	for i := 0; i < len(s) && '0' <= s[i] && s[i] <= '9'; i++ {
		n = n*10 + int(s[i]-'0')
	}
	return sign * n
}

// member is one name and value of a JSON object, in file order.
type member struct {
	name  string
	value json.RawMessage
}

// readSpeciesJSON reads the JSON format: an array of objects whose members
// are looked up by name without regard to case, the first match winning.
// Values of the wrong type or out of range are ignored.
//
// Two quirks of the C engine (cfgfile.c in v7.5.17) are kept, so that both
// engines create the same species from the same file: "tech-ls" sets the
// military tech level, and "x-mi-base" sets the manufacturing base as well
// as the mining base, replacing "x-ma-base".
func readSpeciesJSON(name string) ([]*SpeciesConfig, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var elems []json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&elems); err != nil {
		return nil, fmt.Errorf("%s: does not contain an array: %w", name, err)
	}
	if len(elems) == 0 {
		return nil, fmt.Errorf("%s: contains no data", name)
	} else if len(elems) > MaxSpecies {
		return nil, fmt.Errorf("%s: too many species (expect 0..%d, got %d)", name, MaxSpecies, len(elems))
	}
	var out []*SpeciesConfig
	for _, elem := range elems {
		members, err := objectMembers(elem)
		if err != nil {
			return nil, fmt.Errorf("%s: array must contain only objects", name)
		}
		get := func(key string) json.RawMessage {
			for _, m := range members {
				if strings.EqualFold(m.name, key) {
					return m.value
				}
			}
			return nil
		}
		str := func(key string, dst *string) {
			var s string
			if v := get(key); len(v) > 0 && v[0] == '"' && json.Unmarshal(v, &s) == nil {
				*dst = s
			}
		}
		num := func(key string, limit int, dst *int) {
			if n, ok := jsonInt(get(key)); ok && 0 <= n && n <= limit {
				*dst = n
			}
		}
		c := &SpeciesConfig{}
		str("email", &c.Email)
		str("name", &c.Name)
		str("homeworld", &c.Homeworld)
		str("govt-name", &c.GovtName)
		str("govt-type", &c.GovtType)
		num("tech-ml", 99, &c.ML)
		num("tech-gv", 99, &c.GV)
		num("tech-ls", 99, &c.ML)
		num("tech-bi", 99, &c.BI)
		if v := get("x-bridges"); bytes.Equal(v, []byte("true")) || bytes.Equal(v, []byte("false")) {
			c.Experimental.MakeBridges = bytes.Equal(v, []byte("true"))
		}
		x := &c.Experimental
		num("x-econ-units", 99999999, &x.EconUnits)
		num("x-ma-base", 99999999, &x.MABase)
		num("x-mi-base", 99999999, &x.MIBase)
		num("x-mi-base", 99999999, &x.MABase)
		num("x-ship-yards", 99, &x.ShipYards)
		num("x-tech-bi", 999, &x.TechBI)
		num("x-tech-gv", 999, &x.TechGV)
		num("x-tech-ls", 999, &x.TechLS)
		num("x-tech-ma", 999, &x.TechMA)
		num("x-tech-mi", 999, &x.TechMI)
		num("x-tech-ml", 999, &x.TechML)
		out = append(out, c)
	}
	return out, nil
}

// objectMembers returns the members of a JSON object in file order,
// duplicates included.
func objectMembers(raw json.RawMessage) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	var members []member
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var m member
		m.name, _ = tok.(string)
		if err := dec.Decode(&m.value); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, nil
}

// jsonInt returns a JSON number as an int, truncated toward zero and
// clamped to 32 bits as the C engine's JSON parser does. ok is false when
// the value is not a number.
func jsonInt(v json.RawMessage) (n int, ok bool) {
	f, err := strconv.ParseFloat(string(v), 64)
	if len(v) == 0 || (v[0] != '-' && (v[0] < '0' || v[0] > '9')) || err != nil {
		return 0, false
	}
	switch {
	case f >= math.MaxInt32:
		return math.MaxInt32, true
	case f <= math.MinInt32:
		return math.MinInt32, true
	}
	return int(f), true
}
