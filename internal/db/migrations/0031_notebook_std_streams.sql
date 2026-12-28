-- Give the Jupyter Notebook template (0024) FILE outputs for the job's stdout and
-- stderr, which the Slurm script writes to stdout.txt and stderr.txt in the work
-- directory. A notebook session tracks both in place, so a session whose Jupyter
-- Server failed to start can be diagnosed from them. Added only where the template
-- exists; AutoMigrate adds the same rows through linkspan.SeedNotebookTemplate, and
-- ON CONFLICT lets either path run after the other.

INSERT INTO "application_template_outputs" ("output_id","template_id","output_type","output_name","display_name","output_description") SELECT '3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a23','3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21','FILE','stdout.txt','Standard output','What the job wrote to stdout: Linkspan''s and the Jupyter Server''s log.' WHERE EXISTS (SELECT 1 FROM "application_templates" WHERE "template_id" = '3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21') ON CONFLICT DO NOTHING;

INSERT INTO "application_template_outputs" ("output_id","template_id","output_type","output_name","display_name","output_description") SELECT '3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a24','3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21','FILE','stderr.txt','Standard error','What the job wrote to stderr: where a failed start reports why.' WHERE EXISTS (SELECT 1 FROM "application_templates" WHERE "template_id" = '3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21') ON CONFLICT DO NOTHING;
