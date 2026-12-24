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
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	appdto "github.com/apache/airavata/api/application/dto"
	appmod "github.com/apache/airavata/api/application/model"
	computedto "github.com/apache/airavata/api/compute/dto"
	datamodel "github.com/apache/airavata/api/data/model"
	processdto "github.com/apache/airavata/api/process/dto"
	procmodel "github.com/apache/airavata/api/process/model"
	"github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/db"

	datarepo "github.com/apache/airavata/api/data/repository"
	datasvc "github.com/apache/airavata/api/data/service"
	iamrepo "github.com/apache/airavata/api/iam/repository"
	sharingrepo "github.com/apache/airavata/api/sharing/repository"
)

// A directory output tracked in place registers a directory data product at the path
// the job writes, points the mapping at it, and gets an in-place staging task, as a file
// output does. A directory output aimed at another data product is refused.
func TestOutputStagingTracksDirectoryInPlace(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := &LaunchService{db: gdb, dataStagingTasks: repository.NewDataStagingTaskRepository(gdb)}

	dirType := appmod.TemplateOutputTypeDirectory
	template := &appdto.TemplateResponse{Outputs: []appdto.TemplateOutputDTO{{OutputID: "out-models", OutputName: "models", OutputType: &dirType}}}
	cluster := &computedto.SlurmClusterConfigResponse{SlurmClusterConfigID: "cfg-1"}
	value := procmodel.TrackInPlace
	mapping := &procmodel.TemplateOutputMapping{TemplateOutputID: ptrTo("out-models"), Value: &value}
	if err := gdb.Create(mapping).Error; err != nil {
		t.Fatal(err)
	}
	batch := &processdto.BatchProcessResponse{OutputMappings: []processdto.OutputMapping{
		{TemplateOutputMappingID: mapping.TemplateOutputMappingID, TemplateOutputID: "out-models", Value: &value},
	}}
	owner := "jdoe"

	if err := s.createOutputStagingTasks(ctx, "proc-1", &owner, "/scratch/jdoe/run", batch, template, cluster); err != nil {
		t.Fatalf("createOutputStagingTasks: %v", err)
	}

	var product datamodel.DataProduct
	if err := gdb.First(&product).Error; err != nil {
		t.Fatalf("no data product registered: %v", err)
	}
	if product.IsFile || product.Path == nil || *product.Path != "/scratch/jdoe/run/models" {
		t.Errorf("product isFile=%v path=%v, want a directory at /scratch/jdoe/run/models", product.IsFile, product.Path)
	}
	if err := gdb.First(mapping, "template_output_mapping_id = ?", mapping.TemplateOutputMappingID).Error; err != nil {
		t.Fatal(err)
	}
	if mapping.Value == nil || *mapping.Value != product.ID {
		t.Errorf("mapping value = %v, want product id %s", mapping.Value, product.ID)
	}
	tasks, err := s.dataStagingTasks.FindByProcessID(ctx, "proc-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || *tasks[0].SourcePath != *tasks[0].DestinationPath {
		t.Errorf("want one in-place staging task, got %d", len(tasks))
	}

	if tasks[0].IsDirectory != true {
		t.Error("in-place staging task is not marked as a directory")
	}
}

// A directory output aimed at a directory data product gets a directory copy task to
// the product's path; aimed at a file data product it is refused.
func TestOutputStagingCopiesDirectoryToProduct(t *testing.T) {
	ctx, s, product := stagingFixture(t)
	owner, storage := "jdoe", "storage-1"
	dirProduct, fileProduct := product("/archive/jdoe/models", false), product("/archive/jdoe/model.bin", true)

	dirType := appmod.TemplateOutputTypeDirectory
	template := &appdto.TemplateResponse{Outputs: []appdto.TemplateOutputDTO{{OutputID: "out-models", OutputName: "models", OutputType: &dirType}}}
	cluster := &computedto.SlurmClusterConfigResponse{SlurmClusterConfigID: "cfg-1"}
	batch := func(value string) *processdto.BatchProcessResponse {
		return &processdto.BatchProcessResponse{OutputMappings: []processdto.OutputMapping{
			{TemplateOutputMappingID: "m-1", TemplateOutputID: "out-models", Value: &value},
		}}
	}

	if err := s.createOutputStagingTasks(ctx, "proc-1", &owner, "/scratch/jdoe/run", batch(dirProduct), template, cluster); err != nil {
		t.Fatalf("createOutputStagingTasks: %v", err)
	}
	tasks, err := s.dataStagingTasks.FindByProcessID(ctx, "proc-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 {
		t.Fatalf("want one staging task, got %d", len(tasks))
	}
	task := tasks[0]
	if !task.IsDirectory || *task.SourcePath != "/scratch/jdoe/run/models" || *task.DestinationPath != "/archive/jdoe/models" ||
		*task.DestinationDataStorageID != storage {
		t.Errorf("task = dir:%v %s -> %s on %s, want a directory copy to /archive/jdoe/models on %s",
			task.IsDirectory, *task.SourcePath, *task.DestinationPath, *task.DestinationDataStorageID, storage)
	}

	if err := s.createOutputStagingTasks(ctx, "proc-2", &owner, "/scratch/jdoe/run", batch(fileProduct), template, cluster); err == nil {
		t.Error("copying a directory output to a file data product was accepted")
	}
}

func ptrTo(s string) *string { return &s }

// stagingFixture returns a launch service over a fresh database that can read data
// products, a context for their owner jdoe, and a function registering one of jdoe's
// products on SCP storage storage-1, returning its id.
func stagingFixture(t *testing.T) (context.Context, *LaunchService, func(path string, isFile bool) string) {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatal(err)
	}
	owner, storage := "jdoe", "storage-1"
	s := &LaunchService{
		db: gdb, dataStagingTasks: repository.NewDataStagingTaskRepository(gdb),
		dataProductService: datasvc.NewDataProductService(gdb, datarepo.NewDataProductRepository(gdb), sharingrepo.NewRepository(gdb),
			nil, nil, iamrepo.NewUserRepository(gdb), iamrepo.NewGroupMemberRepository(gdb),
			datarepo.NewVirtualDataDirectoryRepository(gdb), datarepo.NewVirtualDataFileRepository(gdb)),
	}
	product := func(path string, isFile bool) string {
		p := &datamodel.DataProduct{Path: &path, IsFile: isFile, OwnerID: &owner, DataStorageID: &storage,
			DataStorageType: datamodel.DataStorageTypeSCP, CreatedAt: 1}
		if err := gdb.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	return auth.WithPrincipal(context.Background(), &auth.Principal{Name: owner}), s, product
}

// A directory input is staged as a directory copy from its data product into
// <work dir>/<input name>; a file input still gets a file copy; and an input whose data
// product is of the other kind is refused.
func TestInputStagingCopiesDirectoryFromProduct(t *testing.T) {
	ctx, s, product := stagingFixture(t)
	dirProduct, fileProduct := product("/archive/jdoe/db", false), product("/archive/jdoe/query.fasta", true)

	dirType, fileType := appmod.TemplateInputTypeDirectory, appmod.TemplateInputTypeFile
	template := &appdto.TemplateResponse{Inputs: []appdto.TemplateInputDTO{
		{InputID: "in-db", InputName: "database", InputType: &dirType},
		{InputID: "in-query", InputName: "query", InputType: &fileType},
	}}
	cluster := &computedto.SlurmClusterConfigResponse{SlurmClusterConfigID: "cfg-1"}
	batch := func(db, query string) *processdto.BatchProcessResponse {
		return &processdto.BatchProcessResponse{InputMappings: []processdto.InputMapping{
			{TemplateInputMappingID: "m-db", TemplateInputID: "in-db", Value: &db},
			{TemplateInputMappingID: "m-query", TemplateInputID: "in-query", Value: &query},
		}}
	}

	if err := s.createInputStagingTasks(ctx, "proc-1", "/scratch/jdoe/run", batch(dirProduct, fileProduct), template, cluster); err != nil {
		t.Fatalf("createInputStagingTasks: %v", err)
	}
	tasks, err := s.dataStagingTasks.FindByProcessID(ctx, "proc-1")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, task := range tasks {
		if *task.DestinationDataStorageID != "cfg-1" {
			t.Errorf("task to %s lands on %s, want the cluster cfg-1", *task.DestinationPath, *task.DestinationDataStorageID)
		}
		got[*task.SourcePath+" -> "+*task.DestinationPath] = task.IsDirectory
	}
	want := map[string]bool{
		"/archive/jdoe/db -> /scratch/jdoe/run/database":       true,
		"/archive/jdoe/query.fasta -> /scratch/jdoe/run/query": false,
	}
	if len(got) != len(want) {
		t.Errorf("tasks = %v, want %v", got, want)
	}
	for k, dir := range want {
		if isDir, ok := got[k]; !ok || isDir != dir {
			t.Errorf("task %s: present=%v directory=%v, want directory=%v", k, ok, isDir, dir)
		}
	}

	if err := s.createInputStagingTasks(ctx, "proc-2", "/scratch/jdoe/run", batch(fileProduct, fileProduct), template, cluster); err == nil {
		t.Error("a file data product was accepted for a directory input")
	}
	if err := s.createInputStagingTasks(ctx, "proc-3", "/scratch/jdoe/run", batch(dirProduct, dirProduct), template, cluster); err == nil {
		t.Error("a directory data product was accepted for a file input")
	}
}
