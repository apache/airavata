-- Let a process be cancelled. cancel_requested_at is the flag every step of a run
-- checks before doing more work; execution_id is what the workflow engine needs,
-- alongside the instance id, to cancel a running workflow.

ALTER TABLE "processes" ADD COLUMN "cancel_requested_at" bigint;
ALTER TABLE "process_workflows" ADD COLUMN "execution_id" varchar(36);
