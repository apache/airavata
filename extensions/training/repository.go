package training

import (
	"context"

	runmodel "github.com/apache/airavata/extensions/training/model"

	"gorm.io/gorm"
)

// Repository persists training runs and their attempts.
type Repository struct{ db *gorm.DB }

// NewRepository returns a repository over db.
func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) withAttempts(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Preload("Attempts", func(db *gorm.DB) *gorm.DB {
		return db.Order("attempt ASC")
	})
}

// FindByID returns the run with its attempts, oldest first, or gorm.ErrRecordNotFound.
func (r *Repository) FindByID(ctx context.Context, id string) (*runmodel.TrainingRun, error) {
	var out runmodel.TrainingRun
	if err := r.withAttempts(ctx).First(&out, "training_run_id = ?", id).Error; err != nil {
		return nil, err
	}
	return &out, nil
}

// FindByOwnerID returns the user's runs, newest first.
func (r *Repository) FindByOwnerID(ctx context.Context, userID string) ([]runmodel.TrainingRun, error) {
	var out []runmodel.TrainingRun
	err := r.withAttempts(ctx).Where("user_id = ?", userID).Order("created_at DESC").Find(&out).Error
	return out, err
}

// Create inserts a run.
func (r *Repository) Create(ctx context.Context, run *runmodel.TrainingRun) error {
	return r.db.WithContext(ctx).Omit("Attempts").Create(run).Error
}

// Delete removes a run; its attempts cascade, their processes stay.
func (r *Repository) Delete(ctx context.Context, run *runmodel.TrainingRun) error {
	return r.db.WithContext(ctx).Select("Attempts").Delete(run).Error
}

// UpdateRunCommand replaces the command a run's next attempts are submitted with.
func (r *Repository) UpdateRunCommand(ctx context.Context, id, command string) error {
	return r.db.WithContext(ctx).Model(&runmodel.TrainingRun{}).
		Where("training_run_id = ?", id).Update("run_command", command).Error
}

// CreateAttempt records a process submitted for a run.
func (r *Repository) CreateAttempt(ctx context.Context, attempt *runmodel.TrainingRunAttempt) error {
	return r.db.WithContext(ctx).Create(attempt).Error
}
