/**
*
* Licensed to the Apache Software Foundation (ASF) under one
* or more contributor license agreements. See the NOTICE file
* distributed with this work for additional information
* regarding copyright ownership. The ASF licenses this file
* to you under the Apache License, Version 2.0 (the
* "License"); you may not use this file except in compliance
* with the License. You may obtain a copy of the License at
*
* http://www.apache.org/licenses/LICENSE-2.0
*
* Unless required by applicable law or agreed to in writing,
* software distributed under the License is distributed on an
* "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
* KIND, either express or implied. See the License for the
* specific language governing permissions and limitations
* under the License.
 */

package linkspan

import (
	appmodel "github.com/apache/airavata/api/application/model"
	"gorm.io/gorm"
)

// DefaultNotebookTemplateID is the Jupyter Notebook template the 0024 migration (and,
// under AutoMigrate, SeedNotebookTemplate) installs. A notebook session is a process of
// a deployment of this template unless AIRAVATA_NOTEBOOK_TEMPLATE_ID names another.
const DefaultNotebookTemplateID = "3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21"

// defaultLinkConfigInputID is the seeded template's one input.
const defaultLinkConfigInputID = "3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a22"

// The seeded template's outputs: the job's stdout and stderr, which the Slurm script
// directs to stdout.txt and stderr.txt in the work directory. 0031 adds them to
// databases built from migrations.
const (
	defaultStdoutOutputID = "3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a23"
	defaultStderrOutputID = "3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a24"
)

// LinkConfigInput is the name of the template's FILE input that carries the link
// config: the shell env file of a JupyterLinkConfig. It is staged into the job's work
// directory under this name, so a deployment's run section sources ./link_config.
const LinkConfigInput = "link_config"

// StdoutOutput and StderrOutput name the template's FILE outputs for the job's stdout
// and stderr. A notebook session tracks both in place, so a session whose Jupyter
// Server failed to start can be diagnosed from them.
const (
	StdoutOutput = "stdout.txt"
	StderrOutput = "stderr.txt"
)

// The seeded template. internal/db/migrations/0024_notebook_template.sql and
// 0031_notebook_std_streams.sql insert the same rows for databases built from
// migrations; keep them in step.
const (
	seedNotebookTemplateName        = "Jupyter Notebook"
	seedNotebookTemplateDescription = "Starts a Jupyter Server under Linkspan, linked back to Airavata so the dashboard's Notebooks page can open it. Airavata uploads the link config; a deployment's run section sources ./link_config and runs Linkspan."
	seedLinkConfigDisplayName       = "Link config"
	seedLinkConfigDescription       = "Shell exports Airavata issues for this submission: the link URL and token, the Jupyter token, and the control and Jupyter ports."
	seedStdoutDisplayName           = "Standard output"
	seedStdoutDescription           = "What the job wrote to stdout: Linkspan's and the Jupyter Server's log."
	seedStderrDisplayName           = "Standard error"
	seedStderrDescription           = "What the job wrote to stderr: where a failed start reports why."
)

// SeedNotebookTemplate installs the Jupyter Notebook template when it is missing, and
// adds its stdout and stderr outputs to one seeded before they existed. It is
// idempotent and otherwise leaves an existing template, edited or not, as it is.
func SeedNotebookTemplate(db *gorm.DB) error {
	var existing int64
	if err := db.Model(&appmodel.Template{}).Where("template_id = ?", DefaultNotebookTemplateID).Count(&existing).Error; err != nil {
		return err
	}
	id := DefaultNotebookTemplateID
	if existing > 0 {
		return seedNotebookOutputs(db, id)
	}
	name, description := seedNotebookTemplateName, seedNotebookTemplateDescription
	inputType := appmodel.TemplateInputTypeFile
	inputName, displayName, inputDescription := LinkConfigInput, seedLinkConfigDisplayName, seedLinkConfigDescription
	return db.Create(&appmodel.Template{
		ID:                  id,
		TemplateName:        &name,
		TemplateDescription: &description,
		Public:              true,
		Inputs: []appmodel.TemplateInput{{
			ID:               defaultLinkConfigInputID,
			TemplateID:       &id,
			InputName:        &inputName,
			DisplayName:      &displayName,
			InputDescription: &inputDescription,
			InputType:        &inputType,
			IsRequired:       true,
		}},
		Outputs: notebookOutputs(id),
	}).Error
}

// seedNotebookOutputs adds whichever seeded outputs the template lacks.
func seedNotebookOutputs(db *gorm.DB, templateID string) error {
	for _, out := range notebookOutputs(templateID) {
		var n int64
		if err := db.Model(&appmodel.TemplateOutput{}).Where("output_id = ?", out.ID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := db.Create(&out).Error; err != nil {
			return err
		}
	}
	return nil
}

func notebookOutputs(templateID string) []appmodel.TemplateOutput {
	output := func(id, name, displayName, description string) appmodel.TemplateOutput {
		outputType := appmodel.TemplateOutputTypeFile
		return appmodel.TemplateOutput{
			ID:                id,
			TemplateID:        &templateID,
			OutputType:        &outputType,
			OutputName:        &name,
			DisplayName:       &displayName,
			OutputDescription: &description,
		}
	}
	return []appmodel.TemplateOutput{
		output(defaultStdoutOutputID, StdoutOutput, seedStdoutDisplayName, seedStdoutDescription),
		output(defaultStderrOutputID, StderrOutput, seedStderrDisplayName, seedStderrDescription),
	}
}
