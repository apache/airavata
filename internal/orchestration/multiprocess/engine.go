package multiprocess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"

	applicationmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	processmodel "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	workflowmodel "github.com/apache/airavata/api/workflow/model"
	workflowrepo "github.com/apache/airavata/api/workflow/repository"
	"github.com/apache/airavata/internal/orchestration/singleprocess/events"
)

type MultiProcessWorkflowEngine struct {
	runRepository      *workflowrepo.RunRepository
	templateRepository *workflowrepo.TemplateRepository
	processRepository  *processrepo.ProcessRepository
	// Resolves the application input and output names a workflow mapping uses to the ids
	// process mappings are keyed by.
	applicationRepository *applicationrepo.TemplateRepository
}

// NewMultiProcessWorkflowEngine returns an engine over the given repositories.
func NewMultiProcessWorkflowEngine(
	runs *workflowrepo.RunRepository,
	templates *workflowrepo.TemplateRepository,
	processes *processrepo.ProcessRepository,
	applications *applicationrepo.TemplateRepository,
) *MultiProcessWorkflowEngine {
	return &MultiProcessWorkflowEngine{
		runRepository: runs, templateRepository: templates,
		processRepository: processes, applicationRepository: applications,
	}
}

// Subscribe registers the training service's handlers on the process event bus. It is
// called once at startup.
func (e *MultiProcessWorkflowEngine) Subscribe(bus *events.Bus) {
	bus.Subscribe(events.ProcessCompleted, "multiprocess.onProcessEnded", e.onProcessEnded)
}

func (e *MultiProcessWorkflowEngine) onProcessEnded(ctx context.Context, event events.Event) error {

	run, err := e.runRepository.FindStepRunByProcessID(ctx, event.ProcessID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		slog.Info("Step run not found for process", "processID", event.ProcessID)
		return nil
	}
	if err != nil {
		slog.Error("Error finding step run for process", "processID", event.ProcessID, "error", err)
		return err
	}

	// Mark the step completed. Only a launching or launched step can complete; one that
	// ended otherwise (CANCELLED, FAILED, SKIPPED) keeps its status and must not set off
	// its dependents. One already COMPLETED means the event was delivered again; going on
	// is harmless, since every dependent is claimed before it is fed.
	switch run.Status {
	case workflowmodel.WorkflowStepRunStatusLaunching, workflowmodel.WorkflowStepRunStatusLaunched:
		changed, err := e.runRepository.TransitionStepRun(ctx, run.ID, workflowmodel.WorkflowStepRunStatusCompleted, "Process completed", time.Now().UnixMilli())
		if err != nil {
			slog.Error("Error marking step run completed", "processID", event.ProcessID, "runID", run.ID, "error", err)
			return err
		}
		if !changed {
			// Moved by someone else since it was read, e.g. cancelled.
			slog.Warn("Step run changed status before it could be marked completed", "processID", event.ProcessID, "runID", run.ID)
			return nil
		}
	case workflowmodel.WorkflowStepRunStatusCompleted:
	default:
		slog.Warn("Process completed but its step run cannot complete", "processID", event.ProcessID, "runID", run.ID, "status", run.Status)
		return nil
	}

	slog.Info("Step run found for process", "processID", event.ProcessID, "runID", run.ID)

	step := run.WorkflowStep

	if step == nil {
		slog.Info("Workflow step not found for process", "processID", event.ProcessID)
		return nil
	}

	slog.Info("Workflow step found for process", "processID", event.ProcessID, "stepID", step.ID)
	// Find dependent steps
	dependentSteps, err := e.templateRepository.FindDependentSteps(ctx, step.ID)
	if err != nil {
		slog.Error("Error finding dependent steps for step", "stepID", step.ID, "error", err)
		return err
	}
	slog.Info("Dependent steps found for step", "stepID", step.ID, "dependentSteps", dependentSteps)

	for _, depStep := range dependentSteps {
		currentStepRun, err := e.runRepository.FindStepRunByStepID(ctx, run.WorkflowRunID, depStep.ID)
		if err != nil {
			if err != gorm.ErrRecordNotFound {
				slog.Error("Error finding step run for dependent step", "stepID", depStep.ID, "error", err)
			}
			continue
		}
		if currentStepRun == nil {
			slog.Info("Step run not found for dependent step", "stepID", depStep.ID)
			continue
		}

		slog.Info("Step run found for dependent step", "stepID", depStep.ID, "runID", currentStepRun.ID)
		parentSteps, err := e.templateRepository.FindParentSteps(ctx, currentStepRun.WorkflowStepID)
		if err != nil {
			slog.Error("Error finding parent steps for step", "stepID", currentStepRun.WorkflowStepID, "error", err)
			continue
		}
		slog.Info("Parent steps found for step", "stepID", currentStepRun.WorkflowStepID, "parentSteps", parentSteps)

		readyToRun := true
		// The parents' step runs, by step id, to read the outputs this step's inputs take.
		parentStepRuns := make(map[string]*workflowmodel.WorkflowStepRun, len(parentSteps))
		for _, parentStep := range parentSteps {
			parentStepRun, err := e.runRepository.FindStepRunByStepID(ctx, run.WorkflowRunID, parentStep.ID)
			// A parent whose step run cannot be read is not known to have completed, so
			// the step is not ready.
			if err != nil {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					slog.Error("Error finding step run for parent step", "stepID", parentStep.ID, "error", err)
				}
				readyToRun = false
				continue
			}
			if parentStepRun == nil {
				slog.Info("Step run not found for parent step", "stepID", parentStep.ID)
				readyToRun = false
				continue
			}

			if parentStepRun.Status != "COMPLETED" {
				readyToRun = false
				continue
			}
			parentStepRuns[parentStep.ID] = parentStepRun

			slog.Info("Step run found for parent step", "stepID", parentStep.ID, "runID", parentStepRun.ID)
		}

		if !readyToRun {
			slog.Info("Dependent step is not ready to run", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID)
			continue
		}

		slog.Info("Dependent step is ready to run", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID)
		success, err := e.runRepository.TransitionStepRun(ctx, currentStepRun.ID, workflowmodel.WorkflowStepRunStatusLaunching, "Ready to launch", time.Now().UnixMilli())
		if err != nil || !success {
			slog.Error("Error updating step run status to READY", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID, "error", err)
			continue
		}

		slog.Info("Step run status updated to LAUNCHING", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID)

		// Fed only after the claim above, so one handler alone writes this step's inputs.
		if err := e.overrideProcessInputs(ctx, currentStepRun, parentStepRuns); err != nil {
			slog.Error("Error feeding upstream outputs to step", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID, "error", err)
			if _, terr := e.runRepository.TransitionStepRun(ctx, currentStepRun.ID, workflowmodel.WorkflowStepRunStatusFailed,
				"Could not feed upstream outputs: "+err.Error(), time.Now().UnixMilli()); terr != nil {
				slog.Error("Error marking step run failed", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID, "error", terr)
			}
			continue
		}
	}
	// Handle the process ended event here
	return nil
}

// overrideProcessInputs fills each input of currentStepRun's process that an upstream
// step feeds with the data product that step's process registered for the output read.
func (e *MultiProcessWorkflowEngine) overrideProcessInputs(ctx context.Context, currentStepRun *workflowmodel.WorkflowStepRun, previousStepRuns map[string]*workflowmodel.WorkflowStepRun) error {
	currentStep := currentStepRun.WorkflowStep
	if currentStep == nil {
		return fmt.Errorf("step run %s was loaded without its workflow step", currentStepRun.ID)
	}
	if len(currentStep.UpstreamStepInputMappings) == 0 {
		return nil
	}

	currentProcess, err := e.processRepository.FindByID(ctx, currentStepRun.ProcessID)
	if err != nil {
		return fmt.Errorf("loading process %s of step %s: %w", currentStepRun.ProcessID, currentStep.StepName, err)
	}
	if currentProcess.BatchProcess == nil {
		return fmt.Errorf("process %s of step %s has no batch section", currentProcess.ID, currentStep.StepName)
	}
	currentApplication, err := e.applicationRepository.FindByID(ctx, currentStep.ApplicationTemplateID)
	if err != nil {
		return fmt.Errorf("loading application of step %s: %w", currentStep.StepName, err)
	}

	for _, inputMapping := range currentStep.UpstreamStepInputMappings {
		parentStepRun, ok := previousStepRuns[inputMapping.UpstreamStepID]
		if !ok || parentStepRun == nil {
			return fmt.Errorf("input %s of step %s reads step %s, which has no completed step run in this run",
				inputMapping.StepInputName, currentStep.StepName, inputMapping.UpstreamStepID)
		}
		productID, err := e.upstreamOutputProduct(ctx, parentStepRun, inputMapping.UpstreamOutputName)
		if err != nil {
			return fmt.Errorf("input %s of step %s: %w", inputMapping.StepInputName, currentStep.StepName, err)
		}
		input := findInput(currentApplication, inputMapping.StepInputName)
		if input == nil {
			return fmt.Errorf("step %s's application has no input %s", currentStep.StepName, inputMapping.StepInputName)
		}
		value, err := inputValue(input, productID)
		if err != nil {
			return fmt.Errorf("input %s of step %s: %w", inputMapping.StepInputName, currentStep.StepName, err)
		}
		if err := e.processRepository.SetInputValue(ctx, currentProcess.BatchProcess.ID, input.ID, value); err != nil {
			return fmt.Errorf("setting input %s of step %s: %w", inputMapping.StepInputName, currentStep.StepName, err)
		}
	}
	return nil
}

// upstreamOutputProduct returns the id of the data product a parent step's process
// registered for its output outputName.
func (e *MultiProcessWorkflowEngine) upstreamOutputProduct(ctx context.Context, parentStepRun *workflowmodel.WorkflowStepRun, outputName string) (string, error) {
	parentStep := parentStepRun.WorkflowStep
	if parentStep == nil {
		return "", fmt.Errorf("step run %s was loaded without its workflow step", parentStepRun.ID)
	}
	application, err := e.applicationRepository.FindByID(ctx, parentStep.ApplicationTemplateID)
	if err != nil {
		return "", fmt.Errorf("loading application of step %s: %w", parentStep.StepName, err)
	}
	output := findOutput(application, outputName)
	if output == nil {
		return "", fmt.Errorf("step %s's application has no output %s", parentStep.StepName, outputName)
	}
	process, err := e.processRepository.FindByID(ctx, parentStepRun.ProcessID)
	if err != nil {
		return "", fmt.Errorf("loading process %s of step %s: %w", parentStepRun.ProcessID, parentStep.StepName, err)
	}
	if process.BatchProcess == nil {
		return "", fmt.Errorf("process %s of step %s has no batch section", process.ID, parentStep.StepName)
	}
	for _, m := range process.BatchProcess.OutputMappings {
		if m.TemplateOutputID == nil || *m.TemplateOutputID != output.ID {
			continue
		}
		if m.Value == nil || *m.Value == "" || *m.Value == processmodel.TrackInPlace {
			return "", fmt.Errorf("output %s of step %s was not registered as a data product", outputName, parentStep.StepName)
		}
		return *m.Value, nil
	}
	return "", fmt.Errorf("process %s of step %s has no mapping for output %s", process.ID, parentStep.StepName, outputName)
}

// inputValue renders a data product id as the value of input.
func inputValue(input *applicationmodel.TemplateInput, productID string) (string, error) {
	if input.InputType == nil {
		return "", fmt.Errorf("input has no type")
	}
	switch *input.InputType {
	case applicationmodel.TemplateInputTypeFile, applicationmodel.TemplateInputTypeDirectory:
		return productID, nil
	case applicationmodel.TemplateInputTypeFileList:
		b, err := json.Marshal(map[string][]string{"values": {productID}})
		return string(b), err
	default:
		return "", fmt.Errorf("a data product cannot feed an input of type %s", *input.InputType)
	}
}

func findInput(t *applicationmodel.Template, name string) *applicationmodel.TemplateInput {
	for i := range t.Inputs {
		if t.Inputs[i].InputName != nil && *t.Inputs[i].InputName == name {
			return &t.Inputs[i]
		}
	}
	return nil
}

func findOutput(t *applicationmodel.Template, name string) *applicationmodel.TemplateOutput {
	for i := range t.Outputs {
		if t.Outputs[i].OutputName != nil && *t.Outputs[i].OutputName == name {
			return &t.Outputs[i]
		}
	}
	return nil
}
