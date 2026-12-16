package gateway

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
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

// property is the schema of an object's member: its properties entry, or the patternProperties
// it matches and additionalProperties.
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
		if patterns, ok := n["patternProperties"].(map[string]any); ok {
			for pattern, p := range patterns {
				re, err := regexp.Compile(pattern)
				if err != nil {
					c.secret = true
					return c
				}
				if re.MatchString(name) {
					c.add(p, c.depth)
					matched = true
				}
			}
		}
		if extra, has := n["additionalProperties"]; has && !matched {
			c.add(extra, c.depth)
		}
	}
	return c
}

// item is the schema of an array's element i: its prefixItems entry, or items.
func (s secretSchema) item(i int) secretSchema {
	c := s.child()
	if c.secret {
		return c
	}
	for _, n := range s.nodes {
		if prefix, ok := n["prefixItems"].([]any); ok && i < len(prefix) {
			c.add(prefix[i], c.depth)
			continue
		}
		switch items := n["items"].(type) {
		case []any:
			if i < len(items) {
				c.add(items[i], c.depth)
			}
		case nil:
		default:
			c.add(items, c.depth)
		}
	}
	return c
}

// resolveRef follows a $ref within the schema itself ("#", "#/$defs/x"); any other reference is
// one the card cannot read.
func resolveRef(root, ref any) (any, bool) {
	pointer, ok := ref.(string)
	if !ok || (pointer != "#" && !strings.HasPrefix(pointer, "#/")) {
		return nil, false
	}
	at := root
	for _, token := range strings.Split(pointer, "/")[1:] {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		switch v := at.(type) {
		case map[string]any:
			if at, ok = v[token]; !ok {
				return nil, false
			}
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			at = v[i]
		default:
			return nil, false
		}
	}
	return at, true
}
