package obs

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

const catalogGolden = `agent_budget_steps|aura.agent.budget.consume.step|aura_agent_budget_consume_step_total|counter|1||Total agent budget steps consumed.|
boundary_in_flight|aura.boundary.in_flight|aura_boundary_in_flight|updowncounter|1|operation,tool_class,transport|Current in-flight instrumented boundaries.|
agent_tool_dispatch|aura.agent.tool.dispatch|aura_agent_tool_dispatch_total|counter|1||Total tool calls dispatched by the agent.|
agent_llm_stream_open|aura.agent.llm.stream.open|aura_agent_llm_stream_open_total|counter|1||Total LLM stream open attempts.|
agent_llm_stream_retry|aura.agent.llm.stream.retry|aura_agent_llm_stream_retry_total|counter|1||Total LLM stream open retries.|
agent_tool_duration|aura.agent.tool.duration|aura_agent_tool_duration_seconds|histogram|s|tool_class,outcome|Tool execution duration.|0.001,0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30,60
agent_turns|aura.agent.turn|aura_agent_turn_total|counter|1|outcome|Total agent turns by terminal outcome.|
agent_llm_duration|aura.agent.llm.call.duration|aura_agent_llm_call_duration_seconds|histogram|s|outcome,error_class|LLM call duration from stream open through full drain.|0.01,0.05,0.1,0.25,0.5,1,2.5,5,10,30,60,120
agent_llm_errors|aura.agent.llm.errors|aura_agent_llm_errors_total|counter|1|error_class|Total LLM errors by bounded class.|
agent_tool_errors|aura.agent.tool.errors|aura_agent_tool_errors_total|counter|1|tool_class,error_class|Total tool errors by bounded class.|
agent_hooks|aura.agent.hook|aura_agent_hook_total|counter|1|operation,outcome|Total hook outcomes by bounded point and outcome.|
agent_prompt_tokens|aura.agent.prompt.tokens|aura_agent_prompt_tokens_total|counter|1||Total prompt tokens reported by LLM usage.|
agent_completion_tokens|aura.agent.completion.tokens|aura_agent_completion_tokens_total|counter|1||Total completion tokens reported by LLM usage.|
agent_cached_tokens|aura.agent.cached.tokens|aura_agent_cached_tokens_total|counter|1||Total cached prompt tokens reported by LLM usage.|
agent_cost_usd|aura.agent.cost.usd|aura_agent_cost_usd_total|counter|1||Total reported LLM cost in USD.|
agent_span_export_failures|aura.agent.span.export.failures|aura_agent_span_export_failures_total|counter|1||Total OpenTelemetry span export failures.|
agent_span_id_entropy_failures|aura.agent.span.id.entropy.failures|aura_agent_span_id_entropy_failures_total|counter|1||Total recovered span identifier entropy failures.|
agent_prefix_drift|aura.agent.prefix.drift|aura_agent_prefix_drift_total|counter|1||Total cache-stable message prefix drift events.|
agent_teacher_attempts|aura.agent.teacher.attempt|aura_agent_teacher_attempt_total|counter|1|outcome|Total background reasoning-teacher attempts by outcome.|
agent_turn_decisions|aura.agent.turn.decision|aura_agent_turn_decision_total|counter|1|outcome|Total turn effort decisions by source.|
gateway_policy_decisions|aura.gateway.policy.decision|aura_gateway_policy_decision_total|counter|1|outcome|Total tool calls a per-identity policy routed to approval or denied.|
agent_llm_calls|aura.agent.llm.call|aura_agent_llm_call_total|counter|1|outcome,error_class|Total completed LLM call boundaries.|
agent_pause_transitions|aura.agent.pause.transition|aura_agent_pause_transition_total|counter|1|operation,state,outcome|Total pause lifecycle transitions.|
runner_resume_calls|aura.runner.resume|aura_runner_resume_total|counter|1|operation,outcome,error_class|Total runner resume boundaries.|
runner_resume_duration|aura.runner.resume.duration|aura_runner_resume_duration_seconds|histogram|s|operation,outcome|Runner resume boundary duration.|0.001,0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30,60
mcp_calls|aura.mcp.call|aura_mcp_call_total|counter|1|operation,transport,outcome,error_class|Total MCP client and bridge calls.|
mcp_duration|aura.mcp.call.duration|aura_mcp_call_duration_seconds|histogram|s|operation,transport,outcome|MCP client and bridge call duration.|0.001,0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30,60
mcp_reconnects|aura.mcp.reconnect|aura_mcp_reconnect_total|counter|1|server,outcome|Total MCP server reconnects: redials of a mounted server and late mounts of one that failed at start.|
container_health|aura.container.health|aura_container_health|gauge|{state}|container,state|Current health state of each container in Aura's Compose project, 1 on that state.|
container_started_at|aura.container.started_at|aura_container_started_at_seconds|gauge|s|container|Last start time of each container in Aura's Compose project, in Unix seconds.|
db_calls|aura.db.call|aura_db_call_total|counter|1|operation,outcome,error_class|Total database boundaries.|
db_duration|aura.db.call.duration|aura_db_call_duration_seconds|histogram|s|operation,outcome|Database boundary duration.|0.001,0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30,60
scheduler_runs|aura.scheduler.run|aura_scheduler_run_total|counter|1|operation,outcome,error_class|Total scheduler loop and job runs.|
scheduler_duration|aura.scheduler.run.duration|aura_scheduler_run_duration_seconds|histogram|s|operation,outcome|Scheduler run duration.|0.001,0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30,60
scheduler_transitions|aura.scheduler.transition|aura_scheduler_transition_total|counter|1|state,outcome|Total scheduler lifecycle transitions.|
scheduler_consent_refusals|aura.scheduler.consent.refusal|aura_scheduler_consent_refusal_total|counter|1|outcome|Total scheduled-run tool calls refused against their task's consent, by reason.|
listener_transitions|aura.listener.transition|aura_listener_transition_total|counter|1|state,outcome,error_class|Total serving listener lifecycle transitions.|
idempotency_operations|aura.idempotency.operation|aura_idempotency_operation_total|counter|1|operation,state,outcome|Total idempotency registry outcomes.|
retention_operations|aura.retention.operation|aura_retention_operation_total|counter|1|operation,state,outcome,error_class|Total retention policy operations.|
retention_duration|aura.retention.operation.duration|aura_retention_operation_duration_seconds|histogram|s|operation,outcome|Retention operation duration.|0.01,0.05,0.1,0.25,0.5,1,2.5,5,10,30,60,120
retention_bytes|aura.retention.bytes|aura_retention_bytes_total|counter|1|operation,outcome|Total bytes processed by retention.|
retention_backlog|aura.retention.backlog|aura_retention_backlog_items|gauge|items||Current durable non-terminal retention item backlog.|
retention_disk_utilization|aura.retention.disk.utilization|aura_retention_disk_utilization_ratio|gauge|1|state|Current bounded retention disk utilization ratio.|
ingestion_jobs|aura.ingestion.job|aura_ingestion_job_total|counter|1|outcome|Total durable ingestion job terminal outcomes.|
ingestion_queue_depth|aura.ingestion.queue.depth|aura_ingestion_queue_depth_items|gauge|items||Current durable queued ingestion job backlog.|
`

func TestCatalogDescriptorGolden(t *testing.T) {
	if got := CatalogManifest(); got != catalogGolden {
		t.Fatalf("catalog manifest drifted\n--- got ---\n%s\n--- want ---\n%s", got, catalogGolden)
	}
	if err := ValidateCatalog(); err != nil {
		t.Fatalf("ValidateCatalog: %v", err)
	}
}

func TestCatalogDescriptorsHaveOneOwnerAndFiniteAttributes(t *testing.T) {
	seenID := map[InstrumentID]bool{}
	seenOTel := map[string]bool{}
	seenProm := map[string]bool{}
	for _, descriptor := range Catalog() {
		if seenID[descriptor.ID] || seenOTel[descriptor.Name] || seenProm[descriptor.PrometheusName] {
			t.Fatalf("overlapping descriptor ownership: %+v", descriptor)
		}
		seenID[descriptor.ID] = true
		seenOTel[descriptor.Name] = true
		seenProm[descriptor.PrometheusName] = true
		for _, key := range descriptor.Attributes {
			if !IsBoundedAttribute(key) {
				t.Fatalf("descriptor %s has unbounded attribute %q", descriptor.ID, key)
			}
		}
	}
}

func TestCatalogNormalizersFoldUnknownAndSensitiveValuesToOther(t *testing.T) {
	sentinel := "tenant/request/op/tool/raw-error/secret-123"
	for _, key := range AllAttributeKeys() {
		got := NormalizeAttribute(key, sentinel)
		if got != ValueOther {
			t.Errorf("NormalizeAttribute(%q, sentinel) = %q, want other", key, got)
		}
		if strings.Contains(got, "secret") || strings.Contains(got, "request") {
			t.Errorf("NormalizeAttribute leaked sentinel as %q", got)
		}
	}

	toolCases := map[string]string{
		"ask_user":        ToolClassInteraction,
		"web_fetch":       ToolClassWeb,
		"shell_execute":   ToolClassShell,
		"filesystem_read": ToolClassFilesystem,
		"mcp.github.call": ToolClassMCP,
		"secret-tool-123": ValueOther,
	}
	for input, want := range toolCases {
		if got := ClassifyTool(input); got != want {
			t.Errorf("ClassifyTool(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCatalogPreservesBoundedIdempotencyConflictOutcome(t *testing.T) {
	if got := NormalizeAttribute(AttributeOutcome, "conflict"); got != "conflict" {
		t.Fatalf("idempotency conflict outcome normalized to %q, want conflict", got)
	}
}

// The agent ends a turn the model refused (finish content_filter) with this outcome.
func TestCatalogPreservesRefusedTurnOutcome(t *testing.T) {
	if got := NormalizeAttribute(AttributeOutcome, "refused"); got != "refused" {
		t.Fatalf("refused turn outcome normalized to %q, want refused", got)
	}
}

// The container label is the Compose service, never the container name, and the health
// gauge's five states are all bounded values.
func TestCatalogBoundsContainerHealthLabels(t *testing.T) {
	for _, state := range []string{"healthy", "unhealthy", "starting", "none", "stopped"} {
		if !AllowedAttributeValue(AttributeState, state) {
			t.Errorf("state %q is not a bounded value", state)
		}
	}
	for _, service := range []string{"aura", "arcadedb-mcp", "postgres", ValueOther} {
		if !AllowedAttributeValue(AttributeContainer, service) {
			t.Errorf("container %q is not a bounded value", service)
		}
	}
	if AllowedAttributeValue(AttributeContainer, "aura-arcadedb-mcp") {
		t.Error("a container name reached the container label set; only service names belong there")
	}
	for _, id := range []InstrumentID{ContainerHealthID, ContainerStartedAtID} {
		if !slices.Contains(MustDescriptor(id).Attributes, AttributeContainer) {
			t.Errorf("%s does not carry the container label", id)
		}
	}
}

// FoldAttribute keeps a value only on an exact match. The server label carries Aura's three own
// sidecars by name and folds every other server, which an operator names, to other; the CRM
// and browser recipes are Aura's too, but the label's set is the reconnect metric's, less the
// retired calendar. The container label carries the Compose service, never the container name.
func TestFoldAttribute(t *testing.T) {
	for _, tc := range []struct {
		key         AttributeKey
		kept, other []string
	}{
		{
			key:   AttributeServer,
			kept:  []string{"memory", "whatsapp", "mail"},
			other: []string{"calendar", "crm", "browser", "linear", "Memory", "memory ", "", "../secret"},
		},
		{
			key:   AttributeContainer,
			kept:  []string{"aura", "arcadedb-mcp"},
			other: []string{"aura-arcadedb-mcp", "Aura", " aura", "", "tenant/secret-123"},
		},
	} {
		for _, value := range tc.kept {
			if got := FoldAttribute(tc.key, value); got != value {
				t.Errorf("FoldAttribute(%s, %q) = %q, want it kept", tc.key, value, got)
			}
		}
		for _, value := range tc.other {
			if got := FoldAttribute(tc.key, value); got != ValueOther {
				t.Errorf("FoldAttribute(%s, %q) = %q, want other", tc.key, value, got)
			}
		}
	}
	for _, outcome := range []string{"redialled", "late_mounted", "failed"} {
		if !AllowedAttributeValue(AttributeOutcome, outcome) {
			t.Errorf("reconnect outcome %q is not a bounded value", outcome)
		}
	}
	if got := MustDescriptor(MCPReconnectsID).Attributes; !slices.Equal(got, []AttributeKey{AttributeServer, AttributeOutcome}) {
		t.Errorf("reconnect metric attributes = %v, want server and outcome", got)
	}
}

// TestServicesListMatchesCompose keeps the fixed list of services equal to compose.yaml's
// services: keys, so a service added there cannot fold to other unnoticed.
func TestServicesListMatchesCompose(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Services map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &document); err != nil {
		t.Fatalf("parse compose.yaml: %v", err)
	}
	want := slices.Sorted(maps.Keys(document.Services))
	got := slices.Sorted(slices.Values(composeServices))
	if !slices.Equal(got, want) {
		t.Fatalf("compose services drifted\n got: %v\nwant: %v", got, want)
	}
}

func FuzzCatalogNormalizersRemainFinite(f *testing.F) {
	for _, seed := range []string{"", "success", "../secret", strings.Repeat("x", 4096), "mcp.github.call"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		for _, key := range AllAttributeKeys() {
			got := NormalizeAttribute(key, value)
			if !AllowedAttributeValue(key, got) {
				t.Fatalf("NormalizeAttribute(%q, %q) produced non-finite %q", key, value, got)
			}
		}
		if got := ClassifyTool(value); !AllowedAttributeValue(AttributeToolClass, got) {
			t.Fatalf("ClassifyTool(%q) produced non-finite %q", value, got)
		}
	})
}

// classedError answers its own class, the way a typed provider error does.
type classedError struct{ class, text string }

func (e classedError) Error() string      { return e.text }
func (e classedError) ErrorClass() string { return e.class }

// TestErrorClassAsksTheErrorBeforeReadingIt: a typed answer anywhere in the chain wins over
// the text, and an empty answer falls back to reading the text.
func TestErrorClassAsksTheErrorBeforeReadingIt(t *testing.T) {
	typed := fmt.Errorf("stream open: %w", classedError{class: "unavailable", text: "llm: provider returned HTTP 429"})
	if got := ErrorClass(typed); got != "unavailable" {
		t.Errorf("typed class = %q, want unavailable", got)
	}
	silent := fmt.Errorf("stream open: %w", classedError{text: "permission denied"})
	if got := ErrorClass(silent); got != "permission" {
		t.Errorf("an empty typed class must fall back to the text: got %q, want permission", got)
	}
	if got := ErrorClass(errors.New("llm: provider returned HTTP 429")); got != ValueOther {
		t.Errorf("control: the bare text reads as %q, want %q", got, ValueOther)
	}
}
