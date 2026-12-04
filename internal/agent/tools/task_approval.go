package tools

import "fmt"

// ApprovalReminderQuestion is the bounded question the approval sweep mints for a task still
// pending_approval (cmd/aura/serve_scheduled_approval.go).
func ApprovalReminderQuestion(kind, taskID string) string {
	return fmt.Sprintf("Scheduled %s task %s needs your approval. Approve or reject it below.", kind, shortScheduledTaskID(taskID))
}
