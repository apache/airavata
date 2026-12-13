-- A data staging task can copy a whole directory rather than one file (directory
-- outputs staged to another data product). Existing tasks copy files.

ALTER TABLE "data_staging_tasks" ADD COLUMN "is_directory" boolean NOT NULL DEFAULT false;
