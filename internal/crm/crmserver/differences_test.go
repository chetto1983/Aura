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
var accepted = []difference{}
