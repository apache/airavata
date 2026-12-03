-- What a training run does when an attempt's job reaches its time limit: NONE leaves
-- it to the owner, RESUBMIT submits the next attempt (extensions/training). Existing
-- runs keep today's behaviour.

ALTER TABLE "training_runs" ADD COLUMN "on_time_limit" varchar(32) NOT NULL DEFAULT 'NONE';
