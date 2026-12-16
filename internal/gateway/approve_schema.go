package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
)

// maxSchemaDepth bounds the walk through a tool's schema and the call's values; past it every
// value is masked, as is a cycle of $refs.
const maxSchemaDepth = 32

// secretSchema is what a tool's input schema says about one value of a call: the subschemas that
// apply to it, and whether any of them marks it writeOnly. Only the schema decides (JSON Schema's
// writeOnly, set by the tool's server), never a field's name. A schema the walk cannot read masks
// what it covers: the card cannot vouch for a value the schema may mark.
type secretSchema struct {
	root   any
	nodes  []map[string]any
	secret bool
	depth  int
}

// parseSecretSchema reads a tool's input schema. An absent schema marks nothing; one that is not
// JSON masks every value.
func parseSecretSchema(raw json.RawMessage) secretSchema {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return secretSchema{}
	}
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return secretSchema{secret: true}
	}
	s := secretSchema{root: root}
	s.add(root, 0)
	return s
}

// add takes in one subschema with the ones it applies through $ref, allOf, anyOf and oneOf. A
// writeOnly that is present and not false marks the value: a mark of the wrong type still says
// the server meant a secret.
func (s *secretSchema) add(v any, depth int) {
	if depth > maxSchemaDepth {
		s.secret = true
		return
	}
	node, ok := v.(map[string]any)
	if !ok {
		_, boolean := v.(bool)
		s.secret = s.secret || !boolean
		return
	}
	if mark, has := node["writeOnly"]; has && mark != false {
		s.secret = true
	}
	if ref, has := node["$ref"]; has {
		target, ok := resolveRef(s.root, ref)
		if !ok {
			s.secret = true
		} else {
			s.add(target, depth+1)
		}
	}
	for _, combinator := range []string{"allOf", "anyOf", "oneOf"} {
		if branches, ok := node[combinator].([]any); ok {
			for _, b := range branches {
				s.add(b, depth+1)
			}
		}
	}
	s.nodes = append(s.nodes, node)
}

// child is the schema one level down in the call's value. Past maxSchemaDepth it masks, schema
// or none, which also bounds the walk over the value.
func (s secretSchema) child() secretSchema {
	depth := s.depth + 1
	return secretSchema{root: s.root, secret: s.secret || depth > maxSchemaDepth, depth: depth}
}

// property is the schema of an object's member: its properties entry, else additionalProperties.
// A member that patternProperties might cover masks: the walk reads no patterns.
func (s secretSchema) property(name string) secretSchema {
	c := s.child()
	if c.secret {
		return c
	}
	for _, n := range s.nodes {
		matched := false
		if props, has := n["properties"]; has {
			m, ok := props.(map[string]any)
			if !ok {
				c.secret = true
				return c
			}
			for key, p := range m {
				// A Go server reads a member into a field whose name matches it in any case,
				// so a key the model spells "PASSWORD" still gets the password's mark.
				if strings.EqualFold(key, name) {
					c.add(p, c.depth)
					matched = true
				}
			}
		}
		if _, has := n["patternProperties"]; has && !matched {
			c.secret = true
			return c
		}
		if extra, has := n["additionalProperties"]; has && !matched {
			c.add(extra, c.depth)
		}
	}
	return c
}

// item is the schema of an array's element: items. An array whose positions have schemas of
// their own (prefixItems, or items as a list) masks: the walk reads no positions.
func (s secretSchema) item() secretSchema {
	c := s.child()
	if c.secret {
		return c
	}
	for _, n := range s.nodes {
		if _, has := n["prefixItems"]; has {
			c.secret = true
			return c
		}
		if items, has := n["items"]; has {
			c.add(items, c.depth)
		}
	}
	return c
}

// resolveRef follows a $ref within the schema's own objects ("#", "#/$defs/x"); any other
// reference is one the card cannot read.
func resolveRef(root, ref any) (any, bool) {
	pointer, ok := ref.(string)
	if !ok || (pointer != "#" && !strings.HasPrefix(pointer, "#/")) {
		return nil, false
	}
	at := root
	for _, token := range strings.Split(pointer, "/")[1:] {
		object, isObject := at.(map[string]any)
		if !isObject {
			return nil, false
		}
		if at, ok = object[strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")]; !ok {
			return nil, false
		}
	}
	return at, true
}
