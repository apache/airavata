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
