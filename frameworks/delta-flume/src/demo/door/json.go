package door

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// object is one in a request that a check reads. A check names what it knows
// and refuses the rest.
type object map[string]any

// list are the objects in a list. Anything else there is an object without
// parts, which no check lets do anything.
func (o object) list(name string) func(func(object) bool) {
	return func(yield func(object) bool) {
		list, ok := o[name].([]any)
		if !ok && o[name] != nil {
			yield(object{"type": name + " that are no list", name + " that are no list": true})
			return
		}
		for _, one := range list {
			one, ok := one.(object)
			if !ok {
				one = object{"type": "something unknown", "something unknown": true}
			}
			if !yield(one) {
				return
			}
		}
	}
}

// only: the object has no other parts than these.
func (o object) only(known []string) (why string) {
	for name := range o {
		if !slices.Contains(known, name) {
			return "the request to the model has " + short(name) + ", which the door does not know"
		}
	}
	return ""
}

// typed: the object is of a known type and has only the parts of that type.
func (o object) typed(known map[string][]string) (why string) {
	kind, _ := o["type"].(string)
	parts, ok := known[kind]
	if !ok {
		return "the request to the model has a part of the type " + short(kind) + ", which the door does not know"
	}
	return o.only(append([]string{"type", "cache_control"}, parts...))
}

// What a request can hold. A long conversation has some ten thousand values;
// each takes more memory than it has characters.
const (
	maxDepth  = 100
	maxValues = 500_000
)

// decode reads JSON and refuses a name that is there twice, because the door
// and the API could each read another one of them.
func decode(text []byte) (any, error) {
	r := reader{Decoder: json.NewDecoder(bytes.NewReader(text))}
	r.UseNumber()
	value, err := r.next(0)
	if err != nil {
		return nil, err
	}
	if _, err := r.Token(); err != io.EOF {
		return nil, fmt.Errorf("something follows it")
	}
	return value, nil
}

type reader struct {
	*json.Decoder
	values int
}

func (r *reader) next(depth int) (any, error) {
	if r.values++; depth > maxDepth || r.values > maxValues {
		return nil, fmt.Errorf("it has too many parts")
	}
	token, err := r.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		o := object{}
		for r.More() {
			name, err := r.Token()
			if err != nil {
				return nil, err
			}
			key := name.(string)
			if _, twice := o[key]; twice {
				return nil, fmt.Errorf("%q is there twice", short(key))
			}
			if o[key], err = r.next(depth + 1); err != nil {
				return nil, err
			}
		}
		_, err = r.Token()
		return o, err
	case json.Delim('['):
		list := []any{}
		for r.More() {
			value, err := r.next(depth + 1)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err = r.Token()
		return list, err
	}
	return token, nil
}
