package media

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
)

// Fields are the values of the fields a kind of a plugin has, by name.
type Fields map[string]Value

// Value is what a field holds: a text, or the rows of a field of the type rows.
// In JSON it is a string or a list of objects.
type Value struct {
	Text string
	Rows []map[string]string // by the name of the column
}

func (v Value) IsZero() bool { return v.Text == "" && len(v.Rows) == 0 }

func (v Value) equal(o Value) bool {
	return v.Text == o.Text && slices.EqualFunc(v.Rows, o.Rows, maps.Equal[map[string]string, map[string]string])
}

// Equal reports whether two sets of values are the same.
func (f Fields) Equal(o Fields) bool { return maps.EqualFunc(f, o, Value.equal) }

func (v Value) MarshalJSON() ([]byte, error) {
	if v.Rows != nil {
		return json.Marshal(v.Rows)
	}
	return json.Marshal(v.Text)
}

func (v *Value) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var rows []map[string]cell
		if err := json.Unmarshal(b, &rows); err != nil {
			return errors.New("a field of the type rows is a list of objects")
		}
		*v = Value{Rows: []map[string]string{}}
		for _, r := range rows {
			row := map[string]string{}
			for name, c := range r {
				row[name] = string(c)
			}
			v.Rows = append(v.Rows, row)
		}
		return nil
	}
	var c cell
	err := json.Unmarshal(b, &c)
	*v = Value{Text: string(c)}
	return err
}

// cell is a text that may also be written as a number.
type cell string

func (c *cell) UnmarshalJSON(b []byte) error {
	var x any
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	switch x := x.(type) {
	case nil:
		*c = ""
	case string:
		*c = cell(x)
	case float64:
		*c = cell(strconv.FormatFloat(x, 'f', -1, 64))
	default:
		return errors.New("the value of a field is a text or a number")
	}
	return nil
}
