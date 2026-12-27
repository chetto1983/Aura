//go:build db_integration

package crmserver_test

// difference is one way the service answers otherwise than Relaticle, on purpose.
type difference struct {
	// reason is why, with the section of the spec or the ruling that decided it.
	reason string
	// files are the answers it is about, folder/name without the extension, as path.Match patterns.
	// A folder is always named: each pattern must explain something in its folder, or the replay of
	// that folder fails, so that the list never excuses more than is still different.
	files []string
	// settle makes want and got agree on what may differ, and leaves the rest for the comparison.
	settle func(want, got *answer)
}

// accepted is the one list of differences from Relaticle. Whatever is not here is a defect.
var accepted = []difference{
	{reason: "R13: the words of a refusal are ours", files: []string{"records/*"}, settle: ourRefusal},
	{reason: "R13: the explanatory texts of a schema are ours", files: []string{"records/schema-*"}, settle: ourSchemaTexts},
	{reason: "R14: no conditions on a related record's fields", files: []string{"records/schema-*"}, settle: noRelatedConditions},
}

// failureText is what a tool says when the fault is not the caller's.
const failureText = "Il CRM non è riuscito a rispondere, riprova tra poco."

// ourRefusal leaves to compare that both refuse, as long as ours says something.
func ourRefusal(want, got *answer) {
	if !want.IsError || !got.IsError {
		return
	}
	object, _ := got.Value.(map[string]any)
	blocks, _ := object["content"].([]any)
	if len(blocks) != 1 {
		return
	}
	// The words of a failure of ours are not a refusal.
	said, _ := blocks[0].(map[string]any)
	if text, _ := said["text"].(string); text != "" && text != failureText {
		want.Value = got.Value
	}
}

// schemas are the schema objects an answer holds: the structured one and the one in the text.
func schemas(a *answer) []map[string]any {
	object, _ := a.Value.(map[string]any)
	var found []map[string]any
	if structured, ok := object["structuredContent"].(map[string]any); ok {
		found = append(found, structured)
	}
	blocks, _ := object["content"].([]any)
	for _, block := range blocks {
		block, _ := block.(map[string]any)
		if text, ok := block["text"].(map[string]any); ok {
			found = append(found, text)
		}
	}
	return found
}

// members are the objects among the values of the object at key.
func members(of map[string]any, key string) map[string]map[string]any {
	found := map[string]map[string]any{}
	object, _ := of[key].(map[string]any)
	for name, value := range object {
		if member, ok := value.(map[string]any); ok {
			found[name] = member
		}
	}
	return found
}

// sameText blanks a text both sides have, so that one missing is still a difference.
func sameText(want, got map[string]any, key string) {
	_, inWant := want[key].(string)
	_, inGot := got[key].(string)
	if inWant && inGot {
		want[key], got[key] = "", ""
	}
}

// ourSchemaTexts are description, usage and tools_hint of the schema, and the description of each
// of its own and writable fields. A description under options is a person's, and is compared.
func ourSchemaTexts(want, got *answer) {
	gotten := schemas(got)
	for i, wanted := range schemas(want) {
		if i >= len(gotten) {
			return
		}
		for _, key := range []string{"description", "usage", "tools_hint"} {
			sameText(wanted, gotten[i], key)
		}
		for _, group := range []string{"fields", "writable_relationships"} {
			ours := members(gotten[i], group)
			for name, field := range members(wanted, group) {
				sameText(field, ours[name], "description")
			}
		}
	}
}

// noRelatedConditions takes from a relation of filterable_fields the examples of conditions on the
// related record, and the operand that describes them.
func noRelatedConditions(want, got *answer) {
	gotten := schemas(got)
	for i, wanted := range schemas(want) {
		if i >= len(gotten) {
			return
		}
		ours := members(gotten[i], "filterable_fields")
		for name, field := range members(wanted, "filterable_fields") {
			if field["type"] != "relation" {
				continue
			}
			delete(field, "nested_example")
			delete(field, "nested_custom_field_example")
			sameText(field, ours[name], "operand")
		}
	}
}
