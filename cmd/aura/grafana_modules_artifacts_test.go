package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// compose.yaml switches off the bundled data source modules the dashboards do not use. A data
// source provisioned later with a switched-off module would load and answer nothing, so every
// provisioned type must stay on.
func TestGrafanaKeepsTheModulesOfItsProvisionedDataSources(t *testing.T) {
	root := repoRootForTest(t)
	grafana := composeServiceBlock(t, readProjectFile(t, root, "compose.yaml"), "grafana")
	setting := regexp.MustCompile(`GF_PLUGINS_DISABLE_PLUGINS: (\S+)`).FindStringSubmatch(grafana)
	if setting == nil {
		t.Fatal("grafana starts every bundled data source module: GF_PLUGINS_DISABLE_PLUGINS is not set")
	}
	disabled := strings.Split(setting[1], ",")
	sources := readProjectFile(t, root, "observability/grafana/provisioning/datasources/aura.yml")
	types := regexp.MustCompile(`(?m)^    type: (\S+)`).FindAllStringSubmatch(sources, -1)
	if len(types) == 0 {
		t.Fatal("no provisioned data source found")
	}
	for _, source := range types {
		if slices.Contains(disabled, source[1]) {
			t.Errorf("the %s data source is provisioned, but its module is switched off", source[1])
		}
	}
}
