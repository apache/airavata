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

package service_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	applicationmodel "github.com/apache/airavata/api/application/model"
	iammodel "github.com/apache/airavata/api/iam/model"
	processdto "github.com/apache/airavata/api/process/dto"
	processmodel "github.com/apache/airavata/api/process/model"
	model "github.com/apache/airavata/api/workflow/model"
	"github.com/apache/airavata/api/workflow/repository"
	"github.com/apache/airavata/api/workflow/service"
	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/orchestration/multiprocess"
)

// fakeLauncher records the processes launched and fails those in fail.
type fakeLauncher struct {
	launched []string
	fail     map[string]bool
}

func (f *fakeLauncher) LaunchProcess(_ context.Context, id string) (*processdto.Response, error) {
	f.launched = append(f.launched, id)
	if f.fail[id] {
		return nil, errors.New("cluster unreachable")
	}
	return &processdto.Response{}, nil
}

// Launch starts only the steps that read no upstream output: a root that launches is
// LAUNCHED, a root whose launch fails is FAILED, and a step reading a parent stays
// PENDING. A second launch is refused.
func TestLaunchStartsOnlyRootSteps(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open("file::memory:?_pragma=foreign_keys(1)"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithPrincipal(context.Background(), &auth.Principal{Name: "alice"})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(gdb.Create(&iammodel.User{ID: "alice", CreatedAt: 1}).Error)
	appName := "app"
	app := &applicationmodel.Template{TemplateName: &appName}
	must(gdb.Create(app).Error)
	templates, runs := repository.NewTemplateRepository(gdb), repository.NewRunRepository(gdb)
	template := &model.WorkflowTemplate{Name: "wf", Version: "1", OwnerID: "alice", CreatedAt: 1}
	must(templates.Save(ctx, template))

	// a and c read nothing upstream; b reads a.
	step := func(name string) *model.WorkflowStep {
		return &model.WorkflowStep{ID: name, WorkflowTemplateID: template.ID, StepName: name, ApplicationTemplateID: app.ID}
	}
	a, b, c := step("a"), step("b"), step("c")
	b.UpstreamStepInputMappings = []*model.UpstreamStepInputMapping{{WorkflowStepID: "b", StepInputName: "in", UpstreamStepID: "a", UpstreamOutputName: "out"}}
	must(templates.ReplaceGraph(ctx, template.ID, nil, nil, []*model.WorkflowStep{a, b, c}))

	owner := "alice"
	run := &model.WorkflowRun{ID: "run", WorkflowTemplateID: template.ID, Status: model.WorkflowRunStatusPending, OwnerID: owner, CreatedAt: 1}
	procs := map[string]string{}
	for _, s := range []string{"a", "b", "c"} {
		p := &processmodel.Process{OwnerID: &owner}
		must(gdb.Create(p).Error)
		procs[s] = p.ID
		run.StepRuns = append(run.StepRuns, model.WorkflowStepRun{ID: "sr-" + s, WorkflowStepID: s, ProcessID: p.ID, Status: model.WorkflowStepRunStatusPending})
	}
	must(runs.Create(ctx, run))

	launcher := &fakeLauncher{fail: map[string]bool{procs["c"]: true}}
	engine := multiprocess.NewMultiProcessWorkflowEngine(runs, templates, nil, nil, launcher)
	svc := service.NewRunService(gdb, runs, templates, nil, nil, nil, nil, nil, nil, engine)
	got, err := svc.Launch(ctx, "run")
	must(err)

	if got.Status != model.WorkflowRunStatusRunning {
		t.Errorf("run status = %s, want RUNNING", got.Status)
	}
	want := map[string]model.WorkflowStepRunStatus{
		"a": model.WorkflowStepRunStatusLaunched, "b": model.WorkflowStepRunStatusPending, "c": model.WorkflowStepRunStatusFailed,
	}
	for _, sr := range got.StepRuns {
		if sr.Status != want[sr.WorkflowStepID] {
			t.Errorf("step %s status = %s, want %s", sr.WorkflowStepID, sr.Status, want[sr.WorkflowStepID])
		}
	}
	if len(launcher.launched) != 2 {
		t.Errorf("launched %v, want the processes of a and c only", launcher.launched)
	}

	var herr *httpx.Error
	if _, err := svc.Launch(ctx, "run"); !errors.As(err, &herr) || herr.Status != http.StatusConflict {
		t.Errorf("second launch: err = %v, want 409", err)
	}
	if len(launcher.launched) != 2 {
		t.Errorf("second launch launched %v", launcher.launched)
	}
}
