-- The Jupyter Notebook template notebook sessions (extensions/linkspan) are deployments
-- of: one required FILE input, link_config, which Airavata fills with the shell exports
-- a submission's Linkspan links back with. It is staged into the job's work directory
-- as ./link_config, which a deployment's run section sources. Its ids are fixed so
-- AIRAVATA_NOTEBOOK_TEMPLATE_ID defaults to it. AutoMigrate seeds the same rows through
-- linkspan.SeedNotebookTemplate; ON CONFLICT lets either path run after the other.

INSERT INTO "application_templates" ("template_id","template_name","template_description") VALUES ('3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21','Jupyter Notebook','Starts a Jupyter Server under Linkspan, linked back to Airavata so the dashboard''s Notebooks page can open it. Airavata uploads the link config; a deployment''s run section sources ./link_config and runs Linkspan.') ON CONFLICT DO NOTHING;

INSERT INTO "application_template_inputs" ("input_id","template_id","input_name","display_name","input_description","input_type","is_required","default_value") VALUES ('3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a22','3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21','link_config','Link config','Shell exports Airavata issues for this submission: the link URL and token, the Jupyter token, and the control and Jupyter ports.','FILE',true,NULL) ON CONFLICT DO NOTHING;
