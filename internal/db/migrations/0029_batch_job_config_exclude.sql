-- Let a batch job config name nodes the job must not run on (Slurm --exclude). The DDL
-- is what AutoMigrate emits for BatchJobConfig.Exclude — see
-- TestBaselineMigrationMatchesAutoMigrate.

ALTER TABLE "batch_job_configs" ADD COLUMN "exclude" varchar(1024);
