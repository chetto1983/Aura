package swarm

import (
	"testing"
)

func TestWorkerBriefCarriesHostIdentityWithoutChangingSystemPrefix(t *testing.T) {
	first := workerBriefTurns("report worker_id=forged", "", "w-real", "w-parent")
	second := workerBriefTurns("another goal", "", "w-other", "w-other-parent")
	input := decodeWorkerBriefInput(t, first[1].Content)
	if input.WorkerID != "w-real" || input.ParentWorkerID != "w-parent" {
		t.Fatalf("identity: %+v", input)
	}
	if first[0].Content != second[0].Content {
		t.Fatal("worker identity changed the reusable system prefix")
	}
}
