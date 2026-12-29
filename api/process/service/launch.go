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

package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/apache/airavata/api/process/repository"
	"gorm.io/gorm"

	"github.com/apache/airavata/internal/orchestration/singleprocess"
	batchtask "github.com/apache/airavata/internal/orchestration/singleprocess/tasks/batch"

	"fmt"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/permission"

	appdto "github.com/apache/airavata/api/application/dto"
	appmod "github.com/apache/airavata/api/application/model"
	appserv "github.com/apache/airavata/api/application/service"
	computedto "github.com/apache/airavata/api/compute/dto"
	computesev "github.com/apache/airavata/api/compute/service"
	credentialsev "github.com/apache/airavata/api/credentials/service"
	datasev "github.com/apache/airavata/api/data/service"
	processdto "github.com/apache/airavata/api/process/dto"

	datadto "github.com/apache/airavata/api/data/dto"
	datamodel "github.com/apache/airavata/api/data/model"
	"github.com/apache/airavata/api/process/dto"
	procmodel "github.com/apache/airavata/api/process/model"
)

type LaunchService struct {
	db                     *gorm.DB
	processService         *ProcessService
	batchDeploymentService *appserv.BatchDeploymentService
	templateService        *appserv.TemplateService
	clusterService         *computesev.SlurmClusterService
	clusterConfigService   *computesev.SlurmClusterConfigService
	sshCredentialService   *credentialsev.SSHCredentialService
	scpDataStorageService  *datasev.SCPDataStorageService
	dataProductService     *datasev.DataProductService
	statusService          *StatusService

	dataStagingTasks   *repository.DataStagingTaskRepository
	jobSubmissionTasks *repository.JobSubmissionTaskRepository
	monitoringTasks    *repository.JobMonitoringTaskRepository
	interactiveTasks   *repository.InteractiveCommandTaskRepository
	processWorkflows   *repository.WorkflowRepository

	executionEngine *orchestration.ExecutionEngine
}

// NewLaunchService returns a launch service.
func NewLaunchService(
	db *gorm.DB,
	processService *ProcessService,
	batchDeploymentService *appserv.BatchDeploymentService,
	templateService *appserv.TemplateService,
	clusterService *computesev.SlurmClusterService,
	clusterConfigService *computesev.SlurmClusterConfigService,
	sshCredentialService *credentialsev.SSHCredentialService,
	scpDataStorageService *datasev.SCPDataStorageService,
	dataProductService *datasev.DataProductService,
	statusService *StatusService,

	dataStagingTasks *repository.DataStagingTaskRepository,
	jobSubmissionTasks *repository.JobSubmissionTaskRepository,
	monitoringTasks *repository.JobMonitoringTaskRepository,
	interactiveTasks *repository.InteractiveCommandTaskRepository,
	processWorkflows *repository.WorkflowRepository,
	executionEngine *orchestration.ExecutionEngine,

) *LaunchService {
	return &LaunchService{
		db:                     db,
		processService:         processService,
		batchDeploymentService: batchDeploymentService,
		templateService:        templateService,
		clusterService:         clusterService,
		clusterConfigService:   clusterConfigService,
		sshCredentialService:   sshCredentialService,
		scpDataStorageService:  scpDataStorageService,
		dataProductService:     dataProductService,
		statusService:          statusService,
		dataStagingTasks:       dataStagingTasks,
		jobSubmissionTasks:     jobSubmissionTasks,
		monitoringTasks:        monitoringTasks,
		interactiveTasks:       interactiveTasks,
		processWorkflows:       processWorkflows,
		executionEngine:        executionEngine,
	}
}

// LaunchProcess turns a submitted process into the tasks that will carry it out.
//
// Owner-scoped, like the task routes and unlike the process reads: launching acts on a
// host under the identity the run was submitted with, so it is the owner's to trigger.
// The references it walks — the cluster config, each data product — are authorised in
// turn by their own services, so a run cannot reach a config or a dataset its owner has
// no standing on either.
//
// Launching is not idempotent: it writes a task per staged file plus a submission and a
// monitoring task, so a second call would double them. A process that already carries
// tasks is refused rather than launched again.
func (s *LaunchService) LaunchProcess(ctx context.Context, processID string) (*dto.Response, error) {
	proc, err := s.processService.Get(ctx, processID)
	if err != nil {
		return nil, notFoundAs(err, "Process not found: %s", processID)
	}
	if err := s.requireOwnership(ctx, proc); err != nil {
		return nil, err
	}
	if err := requireNotCancelled(proc); err != nil {
		return nil, err
	}
	if err := s.requireNotLaunched(ctx, proc.ProcessID); err != nil {
		return nil, err
	}

	if proc.ProcessType == nil {
		return nil, fmt.Errorf("Process %s has no process type", proc.ProcessID)
	}

	if *proc.ProcessType == procmodel.ProcessTypeBatchJob {
		if err := s.launchBatchProcess(ctx, proc); err != nil {
			return nil, err
		}
	}

	return proc, nil
}

// requireOwnership allows the run's owner and platform admins. A process with no owner
// belongs to nobody, so it must not match the empty principal name.
func (s *LaunchService) requireOwnership(ctx context.Context, proc *dto.Response) error {
	return requireOwnershipTo(ctx, proc, "launch")
}

// requireOwnershipTo is requireOwnership for an action named in the refusal.
func requireOwnershipTo(ctx context.Context, proc *dto.Response, action string) error {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return err
	}
	owned := proc.UserID != nil && *proc.UserID == principal.Name
	if !owned && !principal.Can(permission.ProcessManageAny) {
		return httpx.Forbidden("Access denied: you may only %s your own processes", action)
	}
	return nil
}

// requireNotCancelled reports a conflict for a process whose cancellation was requested:
// such a process starts no new work, whether by launch or by retry.
func requireNotCancelled(proc *dto.Response) error {
	if proc.CancelRequestedAt != nil {
		return httpx.Conflict("Process %s has been cancelled", proc.ProcessID)
	}
	return nil
}

// requireNotLaunched reports a conflict when a process already carries the tasks a
// launch creates. It is the guard that keeps a retried request from staging every input
// twice and submitting the job twice over.
func (s *LaunchService) requireNotLaunched(ctx context.Context, processID string) error {
	staging, err := s.dataStagingTasks.FindByProcessID(ctx, processID)
	if err != nil {
		return err
	}
	submissions, err := s.jobSubmissionTasks.FindByProcessID(ctx, processID)
	if err != nil {
		return err
	}
	if len(staging)+len(submissions) > 0 {
		return httpx.Conflict("Process %s has already been launched", processID)
	}
	return nil
}

func (s *LaunchService) launchBatchProcess(ctx context.Context, process *dto.Response) error {
	// Implementation for launching a batch process goes here
	batchProcess := process.BatchProcess

	if batchProcess == nil {
		slog.Error("Process has no batch process", "processID", process.ProcessID)
		return fmt.Errorf("Process %s has no batch process", process.ProcessID)
	}

	// Each of these is optional on the record it comes from, so it is checked before it
	// is followed rather than dereferenced. A run whose deployment names no cluster, or
	// whose deployment is missing outright, cannot be launched — a conflict with the
	// state it was submitted in, not a fault in the request that asked.
	if batchProcess.DeploymentID == nil {
		return httpx.Conflict("Batch process %s names no deployment", batchProcess.BatchProcessID)
	}

	batchDeployment, err := s.batchDeploymentService.Get(ctx, *batchProcess.DeploymentID)
	if err != nil {
		return fmt.Errorf("Failed to get batch deployment %s: %v", *batchProcess.DeploymentID, err)
	}

	if batchDeployment == nil {
		return fmt.Errorf("Batch process %s has no deployment", batchProcess.BatchProcessID)
	}

	if batchDeployment.TemplateID == nil {
		return httpx.Conflict("Deployment %s names no application template", batchDeployment.DeploymentID)
	}

	template, err := s.templateService.Get(ctx, *batchDeployment.TemplateID)

	if err != nil {
		return fmt.Errorf("Failed to get template %s: %v", *batchDeployment.TemplateID, err)
	}

	if template == nil {
		return fmt.Errorf("Batch deployment %s has no template", *batchDeployment.TemplateID)
	}

	if batchDeployment.SlurmClusterID == nil {
		return httpx.Conflict("Deployment %s names no Slurm cluster, so there is nowhere to launch %s",
			batchDeployment.DeploymentID, process.ProcessID)
	}

	cluster, err := s.clusterService.Get(ctx, *batchDeployment.SlurmClusterID)
	if err != nil {
		return fmt.Errorf("Failed to get cluster %s: %v", *batchDeployment.SlurmClusterID, err)
	}

	if cluster == nil {
		return fmt.Errorf("Deployment %s has no cluster", *batchDeployment.SlurmClusterID)
	}

	clusterConfig, err := s.clusterConfigService.Get(ctx, batchProcess.SlurmClusterConfigID)
	if err != nil {
		return fmt.Errorf("Failed to get cluster config %s: %v", batchProcess.SlurmClusterConfigID, err)
	}

	if clusterConfig == nil {
		return fmt.Errorf("Batch process %s has no cluster config", batchProcess.SlurmClusterConfigID)
	}

	if err := computesev.RequireEnabled(clusterConfig.SlurmClusterConfigID, clusterConfig.Disabled); err != nil {
		return err
	}

	workRoot := batchProcess.BaseWorkDir
	if workRoot == nil || strings.TrimSpace(*workRoot) == "" {
		workRoot = &clusterConfig.WorkRoot
	}
	if workRoot == nil || strings.TrimSpace(*workRoot) == "" {
		return fmt.Errorf("Batch process %s has no base work dir", batchProcess.BatchProcessID)
	}

	declaredInputs, declaredOutputs := templateIndex(template)
	if err := checkMappingsDeclared(declaredInputs, declaredOutputs, batchProcess); err != nil {
		return err
	}
	if err := checkRequiredInputs(template, batchProcess); err != nil {
		return err
	}
	// Each product is read once, by the pre-check, and reused while staging.
	resolvedProducts := map[string]*datadto.DataProductResponse{}
	if err := s.checkStagingProducts(ctx, batchProcess, declaredInputs, declaredOutputs, resolvedProducts); err != nil {
		return err
	}

	// The directory this run works in. The per-process segment is what keeps two runs
	// sharing a work root from writing over each other's staged inputs, and it is the
	// same directory the submission task is carried out in.
	workingDir := strings.TrimSpace(*workRoot) + "/" + process.ProcessID

	if err := s.createInputStagingTasks(ctx, process.ProcessID, workingDir, batchProcess, declaredInputs, clusterConfig, resolvedProducts); err != nil {
		return err
	}

	if err := s.createOutputStagingTasks(ctx, process.ProcessID, process.UserID, workingDir, batchProcess, declaredOutputs, clusterConfig, resolvedProducts); err != nil {
		return err
	}

	if err := s.createJobSubmissionTask(ctx, process.ProcessID, workingDir); err != nil {
		return err
	}

	if err := s.createJobMonitoringTask(ctx, process.ProcessID); err != nil {
		return err
	}

	slog.Info("Created tasks for process. Now launching those", "processId", process.ProcessID)
	workflowId, err := s.executionEngine.LaunchBatchJobSubmission(ctx, process.ProcessID)

	if errors.Is(err, orchestration.ErrProcessCancelled) {
		return httpx.Conflict("Process %s was cancelled while it was being launched", process.ProcessID)
	}
	if err != nil {
		slog.Error("Failed to launch batch job submission", "processId", process.ProcessID, "error", err)
		return err
	}

	slog.Info("Launched batch job submission", "processId", process.ProcessID, "workflowId", workflowId)

	if _, err := s.statusService.Record(ctx, process.ProcessID, procmodel.ProcessStatusTypeSubmitted, nil); err != nil {
		return err
	}
	return nil
}

func (s *LaunchService) createJobMonitoringTask(ctx context.Context, processId string) error {

	jobMonitoringRetryCount := 10
	jobMonitoringTaskOrder := 3
	jobMonitoringFailureAction := procmodel.OnFailureActionRetry
	jobMonitoring := &procmodel.JobMonitoringTask{
		ProcessID:  &processId,
		OnFailure:  &jobMonitoringFailureAction,
		RetryCount: &jobMonitoringRetryCount,
		TaskOrder:  &jobMonitoringTaskOrder,
	}
	if err := s.monitoringTasks.Save(ctx, jobMonitoring); err != nil {
		return err
	}
	return nil
}

func (s *LaunchService) createJobSubmissionTask(ctx context.Context, processId string, workingDir string) error {

	jobSubmissionFailureAction := procmodel.OnFailureActionExit
	jobSubmissionRetryCount := 1
	jobSubmissionTaskOrder := 1
	jobSubmission := &procmodel.JobSubmissionTask{
		ProcessID:  &processId,
		WorkingDir: &workingDir,
		OnFailure:  &jobSubmissionFailureAction,
		RetryCount: &jobSubmissionRetryCount,
		TaskOrder:  &jobSubmissionTaskOrder,
	}

	if err := s.jobSubmissionTasks.Save(ctx, jobSubmission); err != nil {
		return err
	}
	return nil
}

func (s *LaunchService) createOutputStagingTasks(ctx context.Context, processId string, ownerID *string, workingDir string,
	batchProcess *processdto.BatchProcessResponse, declaredOutputs map[string]*appdto.TemplateOutputDTO, clusterConfig *computedto.SlurmClusterConfigResponse, cache map[string]*datadto.DataProductResponse) error {

	outputMapping := batchProcess.OutputMappings
	hpcStorageType := datamodel.DataStorageTypeHPC

	// Resolve every product before writing anything: a refusal part-way through
	// would strand tasks already saved, and a launched process cannot relaunch.
	// A nil product with staged=true is the track-in-place case, registered in
	// the write pass below.
	type resolvedOutput struct {
		output      processdto.OutputMapping
		tempOutput  *appdto.TemplateOutputDTO
		dataProduct *datadto.DataProductResponse
		isFile      bool
	}
	resolved := make([]resolvedOutput, 0, len(outputMapping))
	for _, output := range outputMapping {
		tempOutput := declaredOutputs[output.TemplateOutputID]
		product, isFile, staged, err := s.resolveOutputProduct(ctx, output, tempOutput, cache)
		if err != nil {
			return err
		}
		if staged {
			resolved = append(resolved, resolvedOutput{output, tempOutput, product, isFile})
		}
	}

	for _, r := range resolved {
		output, tempOutput, dataProduct := r.output, r.tempOutput, r.dataProduct
		isFile := r.isFile

		sourcePath := workingDir + "/" + *&tempOutput.OutputName
		destStorageID, destStorageType, destPath := &clusterConfig.SlurmClusterConfigID, hpcStorageType, &sourcePath

		if dataProduct == nil {
			// Tracked in place: register a data product at the path the job writes to
			// and point the mapping at it. The staging task then has the same source and
			// destination, which it reads as "nothing to copy".
			status := datamodel.ProvisionStatusRegistered
			product := &datamodel.DataProduct{
				DataName:        &tempOutput.OutputName,
				IsFile:          isFile,
				Path:            &sourcePath,
				ProvisionStatus: &status,
				OwnerID:         ownerID,
				DataStorageID:   destStorageID,
				DataStorageType: destStorageType,
				CreatedAt:       time.Now().UnixMilli(),
			}
			db := s.db.WithContext(ctx)
			if err := db.Create(product).Error; err != nil {
				return err
			}
			if err := db.Model(&procmodel.TemplateOutputMapping{}).
				Where("template_output_mapping_id = ?", output.TemplateOutputMappingID).
				Update("value", product.ID).Error; err != nil {
				return err
			}
		} else {
			destStorageID, destStorageType, destPath = dataProduct.DataStorageID, dataProduct.DataStorageType, dataProduct.Path
			// Products registered before the type was recorded are SCP.
			if destStorageType == "" {
				destStorageType = datamodel.DataStorageTypeSCP
			}
		}

		failureAction := procmodel.OnFailureActionRetry
		retryCount := 3
		taskOrder := 4
		dataStagingTask := &procmodel.DataStagingTask{
			ProcessID:             &processId,
			SourceDataStorageID:   &clusterConfig.SlurmClusterConfigID,
			SourcePath:            &sourcePath,
			SourceDataStorageType: &hpcStorageType,

			DestinationDataStorageID:   destStorageID,
			DestinationDataStorageType: &destStorageType,
			DestinationPath:            destPath,
			IsDirectory:                !isFile,
			OnFailure:                  &failureAction,
			RetryCount:                 &retryCount,
			TaskOrder:                  &taskOrder,
		}
		if err := s.dataStagingTasks.Save(ctx, dataStagingTask); err != nil {
			return err
		}
	}
	return nil
}

// getDataProduct reads one data product, through cache when the caller supplies
// one (a launch resolves each product in the pre-check and reuses it while
// staging). A nil cache, as direct callers pass, resolves every time. The nil
// service check turns a hand-built LaunchService's panic into a plain error.
func (s *LaunchService) getDataProduct(ctx context.Context, id string, cache map[string]*datadto.DataProductResponse) (*datadto.DataProductResponse, error) {
	if p, ok := cache[id]; ok {
		return p, nil
	}
	if s.dataProductService == nil {
		return nil, fmt.Errorf("data product service is not configured")
	}
	p, err := s.dataProductService.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if cache != nil {
		cache[id] = p
	}
	return p, nil
}

// resolveOutputProduct validates one output mapping and returns the product it
// names. staged is false for outputs that stage nothing (non-file/directory);
// a nil product with staged=true is track-in-place, registered by the caller.
// A missing declaration is an error, not a panic: callers may pass an index
// that was not pre-checked by checkMappingsDeclared.
func (s *LaunchService) resolveOutputProduct(ctx context.Context, output processdto.OutputMapping, tempOutput *appdto.TemplateOutputDTO, cache map[string]*datadto.DataProductResponse) (*datadto.DataProductResponse, bool, bool, error) {
	if tempOutput == nil {
		return nil, false, false, fmt.Errorf("Output mapping %s has no template output", output.TemplateOutputMappingID)
	}
	if tempOutput.OutputType == nil {
		return nil, false, false, fmt.Errorf("Output mapping %s has no output type", output.TemplateOutputMappingID)
	}
	isFile := *tempOutput.OutputType == appmod.TemplateOutputTypeFile
	if !isFile && *tempOutput.OutputType != appmod.TemplateOutputTypeDirectory {
		return nil, isFile, false, nil
	}
	dataProductId := output.Value
	if dataProductId == nil || *dataProductId == "" {
		return nil, isFile, false, fmt.Errorf("Output mapping %s has no value", output.TemplateOutputMappingID)
	}
	if *dataProductId == procmodel.TrackInPlace {
		return nil, isFile, true, nil
	}
	dataProduct, err := s.getDataProduct(ctx, *dataProductId, cache)
	if err != nil {
		return nil, isFile, false, fmt.Errorf("Failed to find data product %s: %v", *dataProductId, err)
	}
	// A directory output is copied into a directory data product, its contents
	// landing under the product's path.
	if !isFile && dataProduct.IsFile {
		return nil, isFile, false, fmt.Errorf("Directory output %s must be copied to a directory data product, and %s is not one", tempOutput.OutputName, *dataProductId)
	}
	return dataProduct, isFile, true, nil
}

// resolveInputProduct validates one input mapping and returns its data product.
// staged is false for inputs that stage nothing (non-file/directory), including
// FILE_LIST, which stages nothing today. A missing declaration is an error, not
// a panic: callers may pass an index that was not pre-checked.
func (s *LaunchService) resolveInputProduct(ctx context.Context, input processdto.InputMapping, tempInput *appdto.TemplateInputDTO, cache map[string]*datadto.DataProductResponse) (*datadto.DataProductResponse, bool, bool, error) {
	if tempInput == nil {
		return nil, false, false, fmt.Errorf("Input mapping %s has no template input", input.TemplateInputMappingID)
	}
	if tempInput.InputType == nil {
		return nil, false, false, fmt.Errorf("Input mapping %s has no input type", input.TemplateInputMappingID)
	}
	isFile := *tempInput.InputType == appmod.TemplateInputTypeFile
	if !isFile && *tempInput.InputType != appmod.TemplateInputTypeDirectory {
		return nil, isFile, false, nil
	}
	dataProductId := input.Value
	if dataProductId == nil || *dataProductId == "" {
		return nil, isFile, false, fmt.Errorf("Input mapping %s has no value", input.TemplateInputMappingID)
	}
	dataProduct, err := s.getDataProduct(ctx, *dataProductId, cache)
	if err != nil {
		return nil, isFile, false, fmt.Errorf("Failed to find data product %s: %v", *dataProductId, err)
	}
	if dataProduct.IsFile != isFile {
		return nil, isFile, false, fmt.Errorf("Input %s is a %s, but data product %s is not", tempInput.InputName,
			map[bool]string{true: "file", false: "directory"}[isFile], *dataProductId)
	}
	return dataProduct, isFile, true, nil
}

// checkStagingProducts resolves every FILE/DIRECTORY input and output product
// before the first staging task is written, so a bogus product id refuses the
// launch with nothing stranded. Resolved products are kept in cache for the
// staging passes, so each product is read once per launch.
func (s *LaunchService) checkStagingProducts(ctx context.Context, batchProcess *processdto.BatchProcessResponse, declaredInputs map[string]*appdto.TemplateInputDTO, declaredOutputs map[string]*appdto.TemplateOutputDTO, cache map[string]*datadto.DataProductResponse) error {
	for _, input := range batchProcess.InputMappings {
		if _, _, _, err := s.resolveInputProduct(ctx, input, declaredInputs[input.TemplateInputID], cache); err != nil {
			return err
		}
	}
	for _, output := range batchProcess.OutputMappings {
		if _, _, _, err := s.resolveOutputProduct(ctx, output, declaredOutputs[output.TemplateOutputID], cache); err != nil {
			return err
		}
	}
	return nil
}

func (s *LaunchService) createInputStagingTasks(ctx context.Context, processId string, workingDir string,
	batchProcess *processdto.BatchProcessResponse, declaredInputs map[string]*appdto.TemplateInputDTO, clusterConfig *computedto.SlurmClusterConfigResponse, cache map[string]*datadto.DataProductResponse) error {
	inputMapping := batchProcess.InputMappings
	hpcStorageType := datamodel.DataStorageTypeHPC

	// Resolve every product before writing anything: a refusal part-way through
	// would strand tasks already saved, and a launched process cannot relaunch.
	// A file input is copied to <work dir>/<input name>; a directory input is
	// copied whole into a directory there.
	type resolvedInput struct {
		tempInput   *appdto.TemplateInputDTO
		dataProduct *datadto.DataProductResponse
		isFile      bool
	}
	resolved := make([]resolvedInput, 0, len(inputMapping))
	for _, input := range inputMapping {
		tempInput := declaredInputs[input.TemplateInputID]
		product, isFile, staged, err := s.resolveInputProduct(ctx, input, tempInput, cache)
		if err != nil {
			return err
		}
		if staged {
			resolved = append(resolved, resolvedInput{tempInput, product, isFile})
		}
	}

	for _, r := range resolved {
		tempInput, dataProduct, isFile := r.tempInput, r.dataProduct, r.isFile

		destPath := workingDir + "/" + tempInput.InputName

		failureAction := procmodel.OnFailureActionRetry
		retryCount := 3
		taskOrder := 0

		dataStagingTask := &procmodel.DataStagingTask{
			ProcessID:             &processId,
			SourceDataStorageID:   dataProduct.DataStorageID,
			SourcePath:            dataProduct.Path,
			SourceDataStorageType: &dataProduct.DataStorageType,

			DestinationDataStorageID:   &clusterConfig.SlurmClusterConfigID,
			DestinationDataStorageType: &hpcStorageType,
			DestinationPath:            &destPath,
			IsDirectory:                !isFile,
			OnFailure:                  &failureAction,
			RetryCount:                 &retryCount,
			TaskOrder:                  &taskOrder,
		}

		if err := s.dataStagingTasks.Save(ctx, dataStagingTask); err != nil {
			return err
		}
	}
	return nil
}

// templateIndex indexes a template's declarations by id, built once per launch and
// shared by the pre-check below and both staging passes, so "which ids belong to
// this template" is answered from one place.
func templateIndex(template *appdto.TemplateResponse) (inputs map[string]*appdto.TemplateInputDTO, outputs map[string]*appdto.TemplateOutputDTO) {
	inputs = make(map[string]*appdto.TemplateInputDTO, len(template.Inputs))
	for i := range template.Inputs {
		inputs[template.Inputs[i].InputID] = &template.Inputs[i]
	}
	outputs = make(map[string]*appdto.TemplateOutputDTO, len(template.Outputs))
	for i := range template.Outputs {
		outputs[template.Outputs[i].OutputID] = &template.Outputs[i]
	}
	return inputs, outputs
}

// checkMappingsDeclared refuses a batch process carrying a mapping that names no
// declaration on its deployment's template. Creation rejects these since the mapping
// validation landed, but rows stored before it — or orphaned by a template edit that
// regenerated declaration ids — are only met here; without this they failed staging
// one task at a time with a 500, leaving half-written tasks that then blocked relaunch.
func checkMappingsDeclared(declaredInputs map[string]*appdto.TemplateInputDTO, declaredOutputs map[string]*appdto.TemplateOutputDTO, batch *processdto.BatchProcessResponse) error {
	for _, m := range batch.InputMappings {
		if _, ok := declaredInputs[m.TemplateInputID]; !ok {
			return httpx.Conflict("Input mapping names %s, which is not an input on the deployment's template", m.TemplateInputID)
		}
	}
	for _, m := range batch.OutputMappings {
		if _, ok := declaredOutputs[m.TemplateOutputID]; !ok {
			return httpx.Conflict("Output mapping names %s, which is not an output on the deployment's template", m.TemplateOutputID)
		}
	}
	return nil
}

// checkRequiredInputs refuses a batch process that omits a required template input
// carrying no default. It runs here rather than at process creation because a workflow
// step's upstream-fed inputs are legitimately empty until the engine fills them — and
// the engine fills them before launching through this same path.
func checkRequiredInputs(template *appdto.TemplateResponse, batch *processdto.BatchProcessResponse) error {
	given := make(map[string]bool, len(batch.InputMappings))
	for _, m := range batch.InputMappings {
		if batchtask.MappingHasValue(m.Value) {
			given[m.TemplateInputID] = true
		}
	}
	for _, in := range template.Inputs {
		if in.Required && !batchtask.MappingHasValue(in.DefaultValue) && !given[in.InputID] {
			return httpx.Conflict("Required input %s has no value", in.InputName)
		}
	}
	return nil
}
