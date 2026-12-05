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

package repository_test

import (
	"context"
	"slices"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/apache/airavata/internal/db"

	applicationmodel "github.com/apache/airavata/api/application/model"
	iammodel "github.com/apache/airavata/api/iam/model"
	model "github.com/apache/airavata/api/workflow/model"
	repository "github.com/apache/airavata/api/workflow/repository"
)

// newDB returns a fresh in-memory database with the schema applied and foreign keys on,
// so a fixture that skips a parent row fails here rather than passing.
func newDB(t *testing.T) *gorm.DB {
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
	return gdb
}

// saveGraph saves a template whose steps all run one application, wired by upstream
// edges given as downstream step name -> the upstream steps it reads, one mapping per
// entry (an upstream named twice yields two mappings). It returns the step ids by name.
func saveGraph(t *testing.T, gdb *gorm.DB, repo *repository.TemplateRepository, name string, steps []string, edges map[string][]string) map[string]string {
	t.Helper()
	ctx := context.Background()

	appName := "app-" + name
	app := &applicationmodel.Template{TemplateName: &appName}
	if err := gdb.Create(app).Error; err != nil {
		t.Fatalf("create application template: %v", err)
	}
	template := &model.WorkflowTemplate{Name: name, Version: "1", OwnerID: "alice", CreatedAt: 1}
	if err := repo.Save(ctx, template); err != nil {
		t.Fatalf("save template: %v", err)
	}

	ids := map[string]string{}
	rows := make([]*model.WorkflowStep, 0, len(steps))
	for _, s := range steps {
		row := &model.WorkflowStep{ID: name + "-" + s, WorkflowTemplateID: template.ID, StepName: s, ApplicationTemplateID: app.ID}
		ids[s] = row.ID
		rows = append(rows, row)
	}
	for _, row := range rows {
		for i, up := range edges[row.StepName] {
			row.UpstreamStepInputMappings = append(row.UpstreamStepInputMappings, &model.UpstreamStepInputMapping{
				WorkflowStepID: row.ID, StepInputName: "in" + string(rune('0'+i)),
				UpstreamStepID: ids[up], UpstreamOutputName: "out" + string(rune('0'+i)),
			})
		}
	}
	if err := repo.ReplaceGraph(ctx, template.ID, nil, nil, rows); err != nil {
		t.Fatalf("replace graph: %v", err)
	}
	return ids
}

func stepNames(steps []*model.WorkflowStep) []string {
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		out = append(out, s.StepName)
	}
	slices.Sort(out)
	return out
}

// FindDependentSteps returns the steps that read an output of the given step directly,
// each once however many of its outputs they read, and nothing from other templates.
func TestFindDependentSteps(t *testing.T) {
	gdb := newDB(t)
	if err := gdb.Create(&iammodel.User{ID: "alice", CreatedAt: 1}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	repo := repository.NewTemplateRepository(gdb)

	//   a ──► b ──► d
	//   └──►► c          (c reads two outputs of a)
	//   e                (no edges)
	ids := saveGraph(t, gdb, repo, "main", []string{"a", "b", "c", "d", "e"}, map[string][]string{
		"b": {"a"},
		"c": {"a", "a"},
		"d": {"b"},
	})
	// Another template whose step reads its own "a": must not leak into main's results.
	saveGraph(t, gdb, repo, "other", []string{"a", "x"}, map[string][]string{"x": {"a"}})

	cases := []struct {
		step string
		want []string
	}{
		{ids["a"], []string{"b", "c"}},
		{ids["b"], []string{"d"}},
		{ids["d"], []string{}},
		{ids["e"], []string{}},
		{"no-such-step", []string{}},
	}
	for _, tc := range cases {
		got, err := repo.FindDependentSteps(context.Background(), tc.step)
		if err != nil {
			t.Fatalf("FindDependentSteps(%s): %v", tc.step, err)
		}
		if names := stepNames(got); !slices.Equal(names, tc.want) {
			t.Errorf("FindDependentSteps(%s) = %v, want %v", tc.step, names, tc.want)
		}
	}

	// The returned steps are full rows, usable without a second read.
	got, _ := repo.FindDependentSteps(context.Background(), ids["b"])
	if len(got) == 1 && (got[0].ID != ids["d"] || got[0].WorkflowTemplateID == "" || got[0].ApplicationTemplateID == "") {
		t.Errorf("dependent step = %+v, want the whole row of d", got[0])
	}
}

// FindParentSteps returns the steps a step reads an output of directly, each once however
// many of its outputs are read, and nothing further upstream or from other templates.
func TestFindParentSteps(t *testing.T) {
	gdb := newDB(t)
	if err := gdb.Create(&iammodel.User{ID: "alice", CreatedAt: 1}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	repo := repository.NewTemplateRepository(gdb)

	//   a ──►► c ──► d     (c reads two outputs of a, and one of b)
	//   b ──►┘
	//   e                  (no edges)
	ids := saveGraph(t, gdb, repo, "main", []string{"a", "b", "c", "d", "e"}, map[string][]string{
		"c": {"a", "a", "b"},
		"d": {"c"},
	})
	// Another template with the same shape: its steps must not show up as main's parents.
	saveGraph(t, gdb, repo, "other", []string{"a", "c"}, map[string][]string{"c": {"a"}})

	cases := []struct {
		step string
		want []string
	}{
		{ids["c"], []string{"a", "b"}},
		{ids["d"], []string{"c"}}, // not a or b: only direct parents
		{ids["a"], []string{}},
		{ids["e"], []string{}},
		{"no-such-step", []string{}},
	}
	for _, tc := range cases {
		got, err := repo.FindParentSteps(context.Background(), tc.step)
		if err != nil {
			t.Fatalf("FindParentSteps(%s): %v", tc.step, err)
		}
		if names := stepNames(got); !slices.Equal(names, tc.want) {
			t.Errorf("FindParentSteps(%s) = %v, want %v", tc.step, names, tc.want)
		}
		for _, s := range got {
			if s.WorkflowTemplateID != got[0].WorkflowTemplateID || s.ID[:len("main-")] != "main-" {
				t.Errorf("FindParentSteps(%s) returned %s from another template", tc.step, s.ID)
			}
		}
	}

	// The returned steps are full rows, usable without a second read.
	got, _ := repo.FindParentSteps(context.Background(), ids["d"])
	if len(got) != 1 || got[0].ID != ids["c"] || got[0].WorkflowTemplateID == "" || got[0].ApplicationTemplateID == "" {
		t.Errorf("parent steps of d = %+v, want the whole row of c", got)
	}
}
