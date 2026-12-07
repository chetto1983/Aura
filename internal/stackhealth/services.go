package stackhealth

import "github.com/chetto1983/aura/internal/obs"

// FoldService returns name when it is one of the services compose.yaml declares, else
// "other": the container label is a closed set, and no free-form name reaches Prometheus.
func FoldService(name string) string {
	if obs.AllowedAttributeValue(obs.AttributeContainer, name) {
		return name
	}
	return obs.ValueOther
}
