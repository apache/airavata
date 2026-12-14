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
	"errors"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/orchestration/singleprocess/events"
	"github.com/apache/airavata/internal/ptr"

	applicationmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	computemodel "github.com/apache/airavata/api/compute/model"
	iammodel "github.com/apache/airavata/api/iam/model"
	processdto "github.com/apache/airavata/api/process/dto"
	processmodel "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	workflowmodel "github.com/apache/airavata/api/workflow/model"
	workflowrepo "github.com/apache/airavata/api/workflow/repository"
)

// fixture is a two-step workflow, search ──► fold, with a run of it. Search's process has
// completed and registered its alignment output as a data product; fold reads that
// alignment into two inputs: alignments (FILE_LIST, no mapping on the process yet) and
// seed (FILE, a mapping the user left empty).
type fixture struct {
	t          *testing.T
	gdb        *gorm.DB
	engine     *MultiProcessWorkflowEngine
	runID      string
	steps      map[string]*workflowmodel.WorkflowStep
	batches    map[string]*processmodel.BatchJobProcess // by step name
	foldInputs map[string]string                        // input name -> template input id
	alignment  *processmodel.TemplateOutputMapping      // search's output mapping
	launcher   *fakeLauncher
}

// fakeLauncher records the processes launched, failing every launch when err is set.
type fakeLauncher struct {
	launched []string
	err      error
}

func (l *fakeLauncher) LaunchProcess(_ context.Context, id string) (*processdto.Response, error) {
	l.launched = append(l.launched, id)
	return nil, l.err
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file::memory:?_pragma=foreign_keys(1)"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	f := &fixture{t: t, gdb: gdb, steps: map[string]*workflowmodel.WorkflowStep{}, batches: map[string]*processmodel.BatchJobProcess{}}
	f.must(gdb.Create(&iammodel.User{ID: "alice", CreatedAt: 1}).Error)

	// Applications.
	file, fileList := applicationmodel.TemplateInputTypeFile, applicationmodel.TemplateInputTypeFileList
	fileOut := applicationmodel.TemplateOutputTypeFile
	search := &applicationmodel.Template{TemplateName: ptr.To("search"),
		Outputs: []applicationmodel.TemplateOutput{{OutputName: ptr.To("alignment"), OutputType: &fileOut}}}
	fold := &applicationmodel.Template{TemplateName: ptr.To("fold"), Inputs: []applicationmodel.TemplateInput{
		{InputName: ptr.To("alignments"), InputType: &fileList, IsRequired: true},
		{InputName: ptr.To("seed"), InputType: &file, IsRequired: true},
	}}
	f.must(gdb.Create(search).Error)
	f.must(gdb.Create(fold).Error)
	f.foldInputs = map[string]string{}
	for _, in := range fold.Inputs {
		f.foldInputs[*in.InputName] = in.ID
	}

	// One process per step, each with a batch section on a shared cluster config.
	cluster := &computemodel.SlurmCluster{ClusterName: "c", HeadnodeHost: "login.hpc.example.edu", HeadnodePort: 22}
	f.must(gdb.Create(cluster).Error)
	config := &computemodel.SlurmClusterConfig{SlurmClusterID: cluster.ID, LoginUser: "jdoe", WorkRoot: "/scratch/jdoe"}
	f.must(gdb.Create(config).Error)
	processes := map[string]string{}
	for _, name := range []string{"search", "fold"} {
		jobConfig := &applicationmodel.BatchJobConfig{WallTimeMinutes: 60, Allocation: "ALLOC"}
		f.must(gdb.Create(jobConfig).Error)
		proc := &processmodel.Process{OwnerID: ptr.To("alice"), ProcessType: ptr.To(processmodel.ProcessTypeBatchJob)}
		f.must(gdb.Create(proc).Error)
		batch := &processmodel.BatchJobProcess{ProcessID: &proc.ID, SlurmClusterConfigID: config.ID, BatchJobConfigID: jobConfig.ID}
		f.must(gdb.Create(batch).Error)
		processes[name], f.batches[name] = proc.ID, batch
	}
	// Search completed: launch swapped TRACK_IN_PLACE for the product it registered.
	f.alignment = &processmodel.TemplateOutputMapping{
		TemplateOutputID: &search.Outputs[0].ID, BatchProcessID: &f.batches["search"].ID, Value: ptr.To("dp-123"),
	}
	f.must(gdb.Create(f.alignment).Error)
	// The user created fold with seed mapped but empty, and alignments not mapped at all.
	f.must(gdb.Create(&processmodel.TemplateInputMapping{
		TemplateInputID: ptr.To(f.foldInputs["seed"]), BatchProcessID: &f.batches["fold"].ID, Value: ptr.To(""),
	}).Error)

	// The workflow and a run of it.
	templates := workflowrepo.NewTemplateRepository(gdb)
	template := &workflowmodel.WorkflowTemplate{Name: "pipeline", Version: "1", OwnerID: "alice", CreatedAt: 1}
	f.must(templates.Save(context.Background(), template))
	searchStep := &workflowmodel.WorkflowStep{ID: "step-search", WorkflowTemplateID: template.ID, StepName: "search", ApplicationTemplateID: search.ID}
	foldStep := &workflowmodel.WorkflowStep{ID: "step-fold", WorkflowTemplateID: template.ID, StepName: "fold", ApplicationTemplateID: fold.ID}
	for _, input := range []string{"alignments", "seed"} {
		foldStep.UpstreamStepInputMappings = append(foldStep.UpstreamStepInputMappings, &workflowmodel.UpstreamStepInputMapping{
			WorkflowStepID: foldStep.ID, StepInputName: input, UpstreamStepID: searchStep.ID, UpstreamOutputName: "alignment",
		})
	}
	f.must(templates.ReplaceGraph(context.Background(), template.ID, nil, nil, []*workflowmodel.WorkflowStep{searchStep, foldStep}))
	f.steps["search"], f.steps["fold"] = searchStep, foldStep

	runs := workflowrepo.NewRunRepository(gdb)
	run := &workflowmodel.WorkflowRun{WorkflowTemplateID: template.ID, Status: workflowmodel.WorkflowRunStatusRunning, OwnerID: "alice", CreatedAt: 1,
		StepRuns: []workflowmodel.WorkflowStepRun{
			{WorkflowStepID: searchStep.ID, ProcessID: processes["search"], Status: workflowmodel.WorkflowStepRunStatusCompleted},
			{WorkflowStepID: foldStep.ID, ProcessID: processes["fold"], Status: workflowmodel.WorkflowStepRunStatusLaunching},
		}}
	f.must(runs.Create(context.Background(), run))
	f.runID = run.ID

	f.launcher = &fakeLauncher{}
	f.engine = NewMultiProcessWorkflowEngine(runs, templates, processrepo.NewProcessRepository(gdb), applicationrepo.NewTemplateRepository(gdb), f.launcher)
	return f
}

func (f *fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

// stepRun loads a step run the way the engine does, through the repository lookup.
func (f *fixture) stepRun(name string) *workflowmodel.WorkflowStepRun {
	f.t.Helper()
	sr, err := f.engine.runRepository.FindStepRunByStepID(context.Background(), f.runID, f.steps[name].ID)
	f.must(err)
	return sr
}

// foldValues returns fold's input mappings: template input id -> value, and the count.
func (f *fixture) foldValues() (map[string]string, int) {
	f.t.Helper()
	var mappings []processmodel.TemplateInputMapping
	f.must(f.gdb.Where("batch_process_id = ?", f.batches["fold"].ID).Find(&mappings).Error)
	out := map[string]string{}
	for _, m := range mappings {
		out[*m.TemplateInputID] = *m.Value
	}
	return out, len(mappings)
}

func TestOverrideProcessInputsFeedsUpstreamProducts(t *testing.T) {
	f := newFixture(t)

	fold := f.stepRun("fold")
	if fold.WorkflowStep == nil || len(fold.WorkflowStep.UpstreamStepInputMappings) != 2 {
		t.Fatalf("FindStepRunByStepID did not load the step with its upstream mappings: %+v", fold.WorkflowStep)
	}
	parents := map[string]*workflowmodel.WorkflowStepRun{f.steps["search"].ID: f.stepRun("search")}
	if err := f.engine.overrideProcessInputs(context.Background(), fold, parents); err != nil {
		t.Fatalf("overrideProcessInputs: %v", err)
	}

	values, n := f.foldValues()
	// FILE takes the bare product id, which is what launch's input staging reads; the
	// empty mapping the user left is filled in place rather than duplicated.
	if got := values[f.foldInputs["seed"]]; got != "dp-123" {
		t.Errorf("seed = %q, want the bare product id dp-123", got)
	}
	// FILE_LIST had no mapping; one is created holding a one-element list.
	if got := values[f.foldInputs["alignments"]]; got != `{"values":["dp-123"]}` {
		t.Errorf("alignments = %q, want a one-element values list", got)
	}
	if n != 2 {
		t.Errorf("fold has %d input mappings, want 2 (one per input)", n)
	}

	// Feeding again, e.g. after a retry, overwrites rather than adding rows.
	f.must(f.engine.overrideProcessInputs(context.Background(), fold, parents))
	if _, n := f.foldValues(); n != 2 {
		t.Errorf("after feeding twice, fold has %d input mappings, want 2", n)
	}
}

func TestOverrideProcessInputsRefusesWhatItCannotFeed(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(*fixture) map[string]*workflowmodel.WorkflowStepRun
		message string
	}{
		{"parent step run missing", func(f *fixture) map[string]*workflowmodel.WorkflowStepRun {
			return map[string]*workflowmodel.WorkflowStepRun{}
		}, "no completed step run"},
		{"output never registered", func(f *fixture) map[string]*workflowmodel.WorkflowStepRun {
			f.must(f.gdb.Model(f.alignment).Update("value", processmodel.TrackInPlace).Error)
			return map[string]*workflowmodel.WorkflowStepRun{f.steps["search"].ID: f.stepRun("search")}
		}, "not registered as a data product"},
		{"parent process has no mapping for the output", func(f *fixture) map[string]*workflowmodel.WorkflowStepRun {
			f.must(f.gdb.Delete(f.alignment).Error)
			return map[string]*workflowmodel.WorkflowStepRun{f.steps["search"].ID: f.stepRun("search")}
		}, "no mapping for output alignment"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			parents := tc.setup(f)
			err := f.engine.overrideProcessInputs(context.Background(), f.stepRun("fold"), parents)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("error = %v, want one mentioning %q", err, tc.message)
			}
		})
	}
}

// setStatus puts a step run in a status directly, to stage a scenario.
func (f *fixture) setStatus(name string, status workflowmodel.WorkflowStepRunStatus) {
	f.t.Helper()
	f.must(f.gdb.Model(&workflowmodel.WorkflowStepRun{}).
		Where("workflow_run_id = ? AND workflow_step_id = ?", f.runID, f.steps[name].ID).
		Update("status", status).Error)
}

// searchCompletes delivers the completion of search's process to the engine.
func (f *fixture) searchCompletes() {
	f.t.Helper()
	f.must(f.engine.onProcessEnded(context.Background(), events.Event{
		Type: events.ProcessCompleted, ProcessID: *f.batches["search"].ProcessID,
	}))
}

// When search's process completes, search is marked COMPLETED, and fold, whose only
// parent is search, is claimed, fed and launched.
func TestOnProcessEndedClaimsAndFeedsReadyDependent(t *testing.T) {
	f := newFixture(t)
	f.setStatus("search", workflowmodel.WorkflowStepRunStatusLaunched)
	f.setStatus("fold", workflowmodel.WorkflowStepRunStatusPending)

	f.searchCompletes()

	if got := f.stepRun("search").Status; got != workflowmodel.WorkflowStepRunStatusCompleted {
		t.Errorf("search = %s, want COMPLETED", got)
	}
	if got := f.stepRun("fold").Status; got != workflowmodel.WorkflowStepRunStatusLaunched {
		t.Errorf("fold = %s, want LAUNCHED", got)
	}
	if len(f.launcher.launched) != 1 || f.launcher.launched[0] != *f.batches["fold"].ProcessID {
		t.Errorf("launched %v, want fold's process", f.launcher.launched)
	}
	if values, _ := f.foldValues(); values[f.foldInputs["seed"]] != "dp-123" {
		t.Errorf("fold's seed = %q, want dp-123", values[f.foldInputs["seed"]])
	}

	// The same event delivered again changes nothing: fold is already claimed.
	f.searchCompletes()
	if got := f.stepRun("fold").Status; got != workflowmodel.WorkflowStepRunStatusLaunched {
		t.Errorf("after redelivery fold = %s, want LAUNCHED", got)
	}
	if len(f.launcher.launched) != 1 {
		t.Errorf("after redelivery launched %v, want one launch", f.launcher.launched)
	}
}

// A completion does not override a step that has already ended otherwise, and does not
// set off its dependents.
func TestOnProcessEndedLeavesCancelledStepAlone(t *testing.T) {
	f := newFixture(t)
	f.setStatus("search", workflowmodel.WorkflowStepRunStatusCancelled)
	f.setStatus("fold", workflowmodel.WorkflowStepRunStatusPending)

	f.searchCompletes()

	if got := f.stepRun("search").Status; got != workflowmodel.WorkflowStepRunStatusCancelled {
		t.Errorf("search = %s, want CANCELLED", got)
	}
	if got := f.stepRun("fold").Status; got != workflowmodel.WorkflowStepRunStatusPending {
		t.Errorf("fold = %s, want PENDING", got)
	}
}

// A parent with no step run in the run is not known to have completed, so its dependent
// is not ready.
func TestOnProcessEndedWaitsForParentWithoutStepRun(t *testing.T) {
	f := newFixture(t)
	f.setStatus("search", workflowmodel.WorkflowStepRunStatusLaunched)
	f.setStatus("fold", workflowmodel.WorkflowStepRunStatusPending)
	// A second parent of fold, in the template but with no step run in this run.
	f.must(f.gdb.Create(&workflowmodel.WorkflowStep{ID: "step-prep", WorkflowTemplateID: f.steps["fold"].WorkflowTemplateID,
		StepName: "prep", ApplicationTemplateID: f.steps["search"].ApplicationTemplateID}).Error)
	f.must(f.gdb.Create(&workflowmodel.UpstreamStepInputMapping{WorkflowStepID: f.steps["fold"].ID,
		StepInputName: "extra", UpstreamStepID: "step-prep", UpstreamOutputName: "alignment"}).Error)

	f.searchCompletes()

	if got := f.stepRun("fold").Status; got != workflowmodel.WorkflowStepRunStatusPending {
		t.Errorf("fold = %s, want PENDING while prep has no step run", got)
	}
}

// A dependent whose launch fails is marked FAILED.
func TestOnProcessEndedMarksFailedLaunch(t *testing.T) {
	f := newFixture(t)
	f.setStatus("search", workflowmodel.WorkflowStepRunStatusLaunched)
	f.setStatus("fold", workflowmodel.WorkflowStepRunStatusPending)
	f.launcher.err = errors.New("cluster unreachable")

	f.searchCompletes()

	if got := f.stepRun("fold"); got.Status != workflowmodel.WorkflowStepRunStatusFailed {
		t.Errorf("fold = %s, want FAILED", got.Status)
	}
	if got := f.runStatus(); got != workflowmodel.WorkflowRunStatusFailed {
		t.Errorf("run = %s, want FAILED", got)
	}
}

// runStatus reads the run's status.
func (f *fixture) runStatus() workflowmodel.WorkflowRunStatus {
	f.t.Helper()
	var run workflowmodel.WorkflowRun
	f.must(f.gdb.First(&run, "workflow_run_id = ?", f.runID).Error)
	return run.Status
}

// The run stays RUNNING while a step is unfinished, and completes with its last step.
func TestRunCompletesWithItsLastStep(t *testing.T) {
	f := newFixture(t)
	f.setStatus("search", workflowmodel.WorkflowStepRunStatusLaunched)
	f.setStatus("fold", workflowmodel.WorkflowStepRunStatusPending)

	f.searchCompletes()
	if got := f.runStatus(); got != workflowmodel.WorkflowRunStatusRunning {
		t.Errorf("after search run = %s, want RUNNING", got)
	}
	f.must(f.engine.onProcessEnded(context.Background(), events.Event{
		Type: events.ProcessCompleted, ProcessID: *f.batches["fold"].ProcessID,
	}))
	if got := f.runStatus(); got != workflowmodel.WorkflowRunStatusCompleted {
		t.Errorf("after fold run = %s, want COMPLETED", got)
	}
}

// A failed process fails its launched step, skips its pending dependents and fails the
// run; a step that ended otherwise keeps its status.
func TestOnProcessFailed(t *testing.T) {
	f := newFixture(t)
	fail := func() {
		f.t.Helper()
		f.must(f.engine.onProcessFailed(context.Background(), events.Event{
			Type: events.ProcessFailed, ProcessID: *f.batches["search"].ProcessID,
		}))
	}
	f.setStatus("search", workflowmodel.WorkflowStepRunStatusLaunched)
	f.setStatus("fold", workflowmodel.WorkflowStepRunStatusPending)
	fail()
	if got := f.stepRun("search").Status; got != workflowmodel.WorkflowStepRunStatusFailed {
		t.Errorf("search = %s, want FAILED", got)
	}
	if got := f.stepRun("fold").Status; got != workflowmodel.WorkflowStepRunStatusSkipped {
		t.Errorf("fold = %s, want SKIPPED", got)
	}
	if got := f.runStatus(); got != workflowmodel.WorkflowRunStatusFailed {
		t.Errorf("run = %s, want FAILED", got)
	}

	f.setStatus("search", workflowmodel.WorkflowStepRunStatusCancelled)
	fail()
	if got := f.stepRun("search").Status; got != workflowmodel.WorkflowStepRunStatusCancelled {
		t.Errorf("search = %s, want CANCELLED", got)
	}
}
