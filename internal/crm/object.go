package crm

import (
	"bytes"
	"encoding/json"
)

// Object is a JSON object that keeps the order of its names: the schema's fields are in the order
// people see them, which a map would lose.
type Object []Pair

// Pair is one name of an Object with its value.
type Pair struct {
	Name  string
	Value any
}

// MarshalJSON writes the names in their order.
func (o Object) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, member := range o {
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := json.Marshal(member.Name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(member.Value)
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}
