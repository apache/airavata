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

// LinkConfigInput is the name of the template's FILE input that carries the link
// config: the shell env file of a JupyterLinkConfig. It is staged into the job's work
// directory under this name, so a deployment's run section sources ./link_config.
const LinkConfigInput = "link_config"

// The seeded template. internal/db/migrations/0024_notebook_template.sql inserts the
// same rows for databases built from migrations; keep the two in step.
const (
	seedNotebookTemplateName        = "Jupyter Notebook"
	seedNotebookTemplateDescription = "Starts a Jupyter Server under Linkspan, linked back to Airavata so the dashboard's Notebooks page can open it. Airavata uploads the link config; a deployment's run section sources ./link_config and runs Linkspan."
	seedLinkConfigDisplayName       = "Link config"
	seedLinkConfigDescription       = "Shell exports Airavata issues for this submission: the link URL and token, the Jupyter token, and the control and Jupyter ports."
)

// SeedNotebookTemplate installs the Jupyter Notebook template when it is missing. It
// is idempotent and leaves an existing template, edited or not, as it is.
func SeedNotebookTemplate(db *gorm.DB) error {
	var existing int64
	if err := db.Model(&appmodel.Template{}).Where("template_id = ?", DefaultNotebookTemplateID).Count(&existing).Error; err != nil || existing > 0 {
		return err
	}
	id, name, description := DefaultNotebookTemplateID, seedNotebookTemplateName, seedNotebookTemplateDescription
	inputType := appmodel.TemplateInputTypeFile
	inputName, displayName, inputDescription := LinkConfigInput, seedLinkConfigDisplayName, seedLinkConfigDescription
	return db.Create(&appmodel.Template{
		ID:                  id,
		TemplateName:        &name,
		TemplateDescription: &description,
		Inputs: []appmodel.TemplateInput{{
			ID:               defaultLinkConfigInputID,
			TemplateID:       &id,
			InputName:        &inputName,
			DisplayName:      &displayName,
			InputDescription: &inputDescription,
			InputType:        &inputType,
			IsRequired:       true,
		}},
	}).Error
}
