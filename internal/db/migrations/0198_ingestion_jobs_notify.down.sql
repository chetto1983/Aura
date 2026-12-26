-- Reverse 0198: the triggers go. A binary from before 0198 notifies its created batches itself.
DROP TRIGGER IF EXISTS paused_states_notify_worker_answer ON aura.paused_states;
DROP TRIGGER IF EXISTS ingestion_jobs_notify_status ON aura.ingestion_jobs;
DROP TRIGGER IF EXISTS ingestion_jobs_notify_insert ON aura.ingestion_jobs;
DROP FUNCTION IF EXISTS aura.notify_ingestion_jobs();
