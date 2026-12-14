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
	processdto "github.com/apache/airavata/api/process/dto"
	processmodel "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	workflowmodel "github.com/apache/airavata/api/workflow/model"
	workflowrepo "github.com/apache/airavata/api/workflow/repository"
	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/orchestration/singleprocess/events"
)

type MultiProcessWorkflowEngine struct {
	runRepository      *workflowrepo.RunRepository
	templateRepository *workflowrepo.TemplateRepository
	processRepository  *processrepo.ProcessRepository
	// Resolves the application input and output names a workflow mapping uses to the ids
	// process mappings are keyed by.
	applicationRepository *applicationrepo.TemplateRepository
	launcher              ProcessLauncher
}

// ProcessLauncher launches one process; the process launch service implements it.
type ProcessLauncher interface {
	LaunchProcess(ctx context.Context, processID string) (*processdto.Response, error)
}

// NewMultiProcessWorkflowEngine returns an engine over the given repositories.
func NewMultiProcessWorkflowEngine(
	runs *workflowrepo.RunRepository,
	templates *workflowrepo.TemplateRepository,
	processes *processrepo.ProcessRepository,
	applications *applicationrepo.TemplateRepository,
	launcher ProcessLauncher,
) *MultiProcessWorkflowEngine {
	return &MultiProcessWorkflowEngine{
		runRepository: runs, templateRepository: templates,
		processRepository: processes, applicationRepository: applications, launcher: launcher,
	}
}

// Subscribe registers the training service's handlers on the process event bus. It is
// called once at startup.
func (e *MultiProcessWorkflowEngine) Subscribe(bus *events.Bus) {
	bus.Subscribe(events.ProcessCompleted, "multiprocess.onProcessEnded", e.onProcessEnded)
	bus.Subscribe(events.ProcessFailed, "multiprocess.onProcessFailed", e.onProcessFailed)
}

// onProcessFailed marks the step a failed process carries out FAILED, if it was
// launching or launched. Its dependents stay PENDING.
func (e *MultiProcessWorkflowEngine) onProcessFailed(ctx context.Context, event events.Event) error {
	run, err := e.runRepository.FindStepRunByProcessID(ctx, event.ProcessID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if run.Status != workflowmodel.WorkflowStepRunStatusLaunching && run.Status != workflowmodel.WorkflowStepRunStatusLaunched {
		return nil
	}
	return e.failStep(ctx, run, "Process failed")
}

// LaunchRoots launches every PENDING step of a run that reads no upstream output; the
// others are launched as their parents complete. The caller has moved the run to RUNNING.
func (e *MultiProcessWorkflowEngine) LaunchRoots(ctx context.Context, runID string) error {
	run, err := e.runRepository.FindByID(ctx, runID)
	if err != nil {
		return err
	}
	for i := range run.StepRuns {
		sr := &run.StepRuns[i]
		parents, err := e.templateRepository.FindParentSteps(ctx, sr.WorkflowStepID)
		if err != nil {
			return err
		}
		if len(parents) > 0 || sr.Status != workflowmodel.WorkflowStepRunStatusPending {
			continue
		}
		if ok, err := e.runRepository.TransitionStepRun(ctx, sr.ID, workflowmodel.WorkflowStepRunStatusLaunching, "Run launched", time.Now().UnixMilli()); err != nil || !ok {
			if err != nil {
				return err
			}
			continue
		}
		if err := e.launchStep(ctx, sr); err != nil {
			return err
		}
	}
	// A run whose every root failed to launch has ended already.
	return e.settleRun(ctx, runID)
}

// failStep marks a step FAILED, every step downstream of it that is still PENDING
// SKIPPED, since it can no longer get its inputs, and then settles the run.
func (e *MultiProcessWorkflowEngine) failStep(ctx context.Context, stepRun *workflowmodel.WorkflowStepRun, reason string) error {
	now := time.Now().UnixMilli()
	if _, err := e.runRepository.TransitionStepRun(ctx, stepRun.ID, workflowmodel.WorkflowStepRunStatusFailed, reason, now); err != nil {
		return err
	}
	queue, seen := []string{stepRun.WorkflowStepID}, map[string]bool{}
	for len(queue) > 0 {
		stepID := queue[0]
		queue = queue[1:]
		dependents, err := e.templateRepository.FindDependentSteps(ctx, stepID)
		if err != nil {
			return err
		}
		for _, dep := range dependents {
			if seen[dep.ID] {
				continue
			}
			seen[dep.ID] = true
			queue = append(queue, dep.ID)
			depRun, err := e.runRepository.FindStepRunByStepID(ctx, stepRun.WorkflowRunID, dep.ID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if depRun.Status == workflowmodel.WorkflowStepRunStatusPending {
				if _, err := e.runRepository.TransitionStepRun(ctx, depRun.ID, workflowmodel.WorkflowStepRunStatusSkipped, "An upstream step failed", now); err != nil {
					return err
				}
			}
		}
	}
	return e.settleRun(ctx, stepRun.WorkflowRunID)
}

// settleRun ends a RUNNING run once none of its steps can still change: COMPLETED when
// every step completed, FAILED otherwise.
func (e *MultiProcessWorkflowEngine) settleRun(ctx context.Context, runID string) error {
	run, err := e.runRepository.FindByID(ctx, runID)
	if err != nil {
		return err
	}
	to := workflowmodel.WorkflowRunStatusCompleted
	for _, sr := range run.StepRuns {
		switch sr.Status {
		case workflowmodel.WorkflowStepRunStatusCompleted:
		case workflowmodel.WorkflowStepRunStatusFailed, workflowmodel.WorkflowStepRunStatusSkipped, workflowmodel.WorkflowStepRunStatusCancelled:
			to = workflowmodel.WorkflowRunStatusFailed
		default:
			return nil // a step is still pending or running
		}
	}
	reason := "Every step completed"
	if to == workflowmodel.WorkflowRunStatusFailed {
		reason = "A step did not complete"
	}
	_, err = e.runRepository.TransitionRun(ctx, runID, workflowmodel.WorkflowRunStatusRunning, to, &reason, time.Now().UnixMilli())
	return err
}

// launchStep launches a claimed (LAUNCHING) step's process as the run's owner, since no
// request is behind it, and marks the step LAUNCHED, or FAILED with the reason.
func (e *MultiProcessWorkflowEngine) launchStep(ctx context.Context, stepRun *workflowmodel.WorkflowStepRun) error {
	run, err := e.runRepository.FindByID(ctx, stepRun.WorkflowRunID)
	if err == nil {
		_, err = e.launcher.LaunchProcess(auth.WithPrincipal(ctx, &auth.Principal{Name: run.OwnerID}), stepRun.ProcessID)
	}
	if err != nil {
		return e.failStep(ctx, stepRun, "Launch failed: "+err.Error())
	}
	_, err = e.runRepository.TransitionStepRun(ctx, stepRun.ID, workflowmodel.WorkflowStepRunStatusLaunched, "Process launched", time.Now().UnixMilli())
	return err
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
		// Only a PENDING step is claimed: one already claimed, launched or ended is left
		// alone, so a redelivered event does not launch it again.
		if currentStepRun.Status != workflowmodel.WorkflowStepRunStatusPending {
			continue
		}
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
			if terr := e.failStep(ctx, currentStepRun, "Could not feed upstream outputs: "+err.Error()); terr != nil {
				slog.Error("Error marking step run failed", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID, "error", terr)
			}
			continue
		}
		if err := e.launchStep(ctx, currentStepRun); err != nil {
			slog.Error("Error recording launch of step", "stepID", currentStepRun.WorkflowStepID, "runID", currentStepRun.ID, "error", err)
		}
	}
	// The last step to complete ends the run.
	return e.settleRun(ctx, run.WorkflowRunID)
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
