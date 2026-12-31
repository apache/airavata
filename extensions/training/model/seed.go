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

package model

import (
	appmodel "github.com/apache/airavata/api/application/model"
	"gorm.io/gorm"
)

// The seeded bash runner template. internal/db/migrations/0022_training_runs.sql
// inserts the same rows for databases built from migrations; keep the two in step.
const (
	seedTemplateName        = "Bash Runner"
	seedTemplateDescription = "Runs a bash command as a batch job. Model training submits its run command through it; a deployment runs it with {{ inputs.run_command[0] }}."
	seedInputDisplayName    = "Run command"
	seedInputDescription    = "The bash the job runs, e.g. a torchrun or srun launch of the training script."
)

// SeedTemplate installs the bash runner template when it is missing. It is idempotent
// and leaves an existing template, edited or not, as it is.
func SeedTemplate(db *gorm.DB) error {
	var existing int64
	if err := db.Model(&appmodel.Template{}).Where("template_id = ?", DefaultTemplateID).Count(&existing).Error; err != nil || existing > 0 {
		return err
	}
	id, name, description := DefaultTemplateID, seedTemplateName, seedTemplateDescription
	inputType := appmodel.TemplateInputTypeString
	inputName, displayName, inputDescription := RunCommandInput, seedInputDisplayName, seedInputDescription
	return db.Create(&appmodel.Template{
		ID:                  id,
		TemplateName:        &name,
		TemplateDescription: &description,
		Public:              true,
		Inputs: []appmodel.TemplateInput{{
			ID:               defaultRunCommandInputID,
			TemplateID:       &id,
			InputName:        &inputName,
			DisplayName:      &displayName,
			InputDescription: &inputDescription,
			InputType:        &inputType,
			IsRequired:       true,
		}},
	}).Error
}
