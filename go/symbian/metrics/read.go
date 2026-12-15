package metrics

import (
	"errors"
	"strconv"

	"gosym/symbian/property"
)

// A Value is one metric as another program published it.
type Value struct {
	Name  string
	Value int64
}

// ErrNone is returned by Read when the program publishes no metrics (it does not use this package, or has not
// published yet).
var ErrNone = errors.New("metrics: none published")

// Read returns the metrics that the program with secure id sid (its UID3) publishes, in its registration order
// (the runtime's first). Any process may read them; gosym/symbian/proc lists the programs and their SIDs.
func Read(sid uint32) ([]Value, error) {
	n, err := property.GetInt(sid, keyChunks)
	if err != nil || n <= 0 {
		return nil, ErrNone
	}
	var js []byte
	for i := 0; i < n; i++ {
		b, err := property.GetBytes(sid, uint32(keyJSON+i), chunkSize)
		if err != nil {
			return nil, err
		}
		js = append(js, b...)
	}
	return parse(js)
}

// parse reads the flat object {"name": int, ...} that Publish writes (no encoding/json: it is large in TinyGo).
func parse(js []byte) ([]Value, error) {
	bad := errors.New("metrics: bad JSON")
	i := 0
	ws := func() {
		for i < len(js) && (js[i] == ' ' || js[i] == '\n' || js[i] == '\t' || js[i] == '\r') {
			i++
		}
	}
	ws()
	if i >= len(js) || js[i] != '{' {
		return nil, bad
	}
	i++
	var out []Value
	for {
		ws()
		if i < len(js) && js[i] == '}' {
			return out, nil
		}
		if i >= len(js) || js[i] != '"' {
			return nil, bad
		}
		j := i + 1
		for j < len(js) && js[j] != '"' {
			if js[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(js) {
			return nil, bad
		}
		name, err := strconv.Unquote(string(js[i : j+1]))
		if err != nil {
			return nil, bad
		}
		i = j + 1
		ws()
		if i >= len(js) || js[i] != ':' {
			return nil, bad
		}
		i++
		ws()
		k := i
		for k < len(js) && (js[k] == '-' || (js[k] >= '0' && js[k] <= '9')) {
			k++
		}
		v, err := strconv.ParseInt(string(js[i:k]), 10, 64)
		if err != nil {
			return nil, bad
		}
		out = append(out, Value{name, v})
		i = k
		ws()
		if i < len(js) && js[i] == ',' {
			i++
		}
	}
}
