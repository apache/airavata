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
	"strings"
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
	_, declaredOutputs := templateIndex(template)

	if err := s.createOutputStagingTasks(ctx, "proc-1", &owner, "/scratch/jdoe/run", batch, declaredOutputs, cluster, nil); err != nil {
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
	_, declaredOutputs := templateIndex(template)

	if err := s.createOutputStagingTasks(ctx, "proc-1", &owner, "/scratch/jdoe/run", batch(dirProduct), declaredOutputs, cluster, nil); err != nil {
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

	if err := s.createOutputStagingTasks(ctx, "proc-2", &owner, "/scratch/jdoe/run", batch(fileProduct), declaredOutputs, cluster, nil); err == nil {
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
			nil, nil, iamrepo.NewUserRepository(gdb), iamrepo.NewGroupMemberRepository(gdb)),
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
	declaredInputs, _ := templateIndex(template)

	if err := s.createInputStagingTasks(ctx, "proc-1", "/scratch/jdoe/run", batch(dirProduct, fileProduct), declaredInputs, cluster, nil); err != nil {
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

	if err := s.createInputStagingTasks(ctx, "proc-2", "/scratch/jdoe/run", batch(fileProduct, fileProduct), declaredInputs, cluster, nil); err == nil {
		t.Error("a file data product was accepted for a directory input")
	}
	if err := s.createInputStagingTasks(ctx, "proc-3", "/scratch/jdoe/run", batch(dirProduct, dirProduct), declaredInputs, cluster, nil); err == nil {
		t.Error("a directory data product was accepted for a file input")
	}
}

// A required input with no default must carry a value by launch time; one with a
// default, or an optional one, need not. "Carry a value" is judged the way the value
// will be read (mappingValue): an empty JSON document is no value at all, while a
// bare data-product id (how FILE inputs and upstream-filled inputs arrive) is one.
func TestCheckRequiredInputs(t *testing.T) {
	defaultValue := `{"value": "5"}`
	template := &appdto.TemplateResponse{Inputs: []appdto.TemplateInputDTO{
		{InputID: "in-seq", InputName: "sequence", Required: true},
		{InputID: "in-models", InputName: "num_models", Required: true, DefaultValue: &defaultValue},
		{InputID: "in-note", InputName: "note"},
	}}
	batch := func(values map[string]*string) *processdto.BatchProcessResponse {
		b := &processdto.BatchProcessResponse{}
		for id, v := range values {
			b.InputMappings = append(b.InputMappings, processdto.InputMapping{TemplateInputID: id, Value: v})
		}
		return b
	}
	withSeq := func(v string) *processdto.BatchProcessResponse {
		return batch(map[string]*string{"in-seq": ptrTo(v)})
	}

	if err := checkRequiredInputs(template, batch(nil)); err == nil || !strings.Contains(err.Error(), "sequence") {
		t.Errorf("no mappings: err = %v, want a refusal naming sequence", err)
	}
	for _, empty := range []string{"", "  ", `{"value":""}`, `{"values":[]}`, `{}`, `{"value":null}`, `[]`,
		`{"values":[""]}`, `{"values":["  ", null]}`, `[""]`, `[null]`,
		`{"value":[]}`, `{"value":{}}`, `{"values":[[]]}`, `{"values":[{},{"a":""}]}`, `{"value":{"a":"  "}}`} {
		if err := checkRequiredInputs(template, withSeq(empty)); err == nil {
			t.Errorf("empty document %q for a required input was accepted", empty)
		}
	}
	for _, given := range []string{`{"value": "/in.fasta"}`, `{"values": ["a"]}`, `{"value": 0}`, "dp-001",
		`{"values":["", "a"]}`, `[" ", 0]`,
		`{"values":[],"value":"x"}`, `{"value":{"a":0}}`, `{"values":["",[["b"]]]}`} {
		if err := checkRequiredInputs(template, withSeq(given)); err != nil {
			t.Errorf("value %q: err = %v, want nil (defaulted and optional inputs need none)", given, err)
		}
	}

	// A default that carries no value is no default: template creation does not stop
	// one, so launch must refuse it the same way it refuses a missing mapping.
	for _, emptyDefault := range []string{`{"value":""}`, `{"values":[]}`, ""} {
		tmpl := &appdto.TemplateResponse{Inputs: []appdto.TemplateInputDTO{
			{InputID: "in-x", InputName: "seq_x", Required: true, DefaultValue: ptrTo(emptyDefault)},
		}}
		if err := checkRequiredInputs(tmpl, batch(nil)); err == nil || !strings.Contains(err.Error(), "seq_x") {
			t.Errorf("empty default %q: err = %v, want a refusal naming seq_x", emptyDefault, err)
		}
	}
}

// A mapping naming no declaration on the template — the shape of rows stored before
// creation-time validation existed — is refused at launch by name, instead of failing
// staging with a 500 part-way through writing tasks.
func TestCheckMappingsDeclared(t *testing.T) {
	template := &appdto.TemplateResponse{
		Inputs:  []appdto.TemplateInputDTO{{InputID: "in-seq", InputName: "sequence"}},
		Outputs: []appdto.TemplateOutputDTO{{OutputID: "out-model", OutputName: "model"}},
	}
	declaredInputs, declaredOutputs := templateIndex(template)
	foreignIn := &processdto.BatchProcessResponse{InputMappings: []processdto.InputMapping{{TemplateInputID: "in-other"}}}
	if err := checkMappingsDeclared(declaredInputs, declaredOutputs, foreignIn); err == nil || !strings.Contains(err.Error(), "in-other") {
		t.Errorf("foreign input mapping: err = %v, want a refusal naming in-other", err)
	}
	foreignOut := &processdto.BatchProcessResponse{OutputMappings: []processdto.OutputMapping{{TemplateOutputID: "out-other"}}}
	if err := checkMappingsDeclared(declaredInputs, declaredOutputs, foreignOut); err == nil || !strings.Contains(err.Error(), "out-other") {
		t.Errorf("foreign output mapping: err = %v, want a refusal naming out-other", err)
	}
	declared := &processdto.BatchProcessResponse{
		InputMappings:  []processdto.InputMapping{{TemplateInputID: "in-seq"}},
		OutputMappings: []processdto.OutputMapping{{TemplateOutputID: "out-model"}},
	}
	if err := checkMappingsDeclared(declaredInputs, declaredOutputs, declared); err != nil {
		t.Errorf("declared mappings: err = %v, want nil", err)
	}
}

// A mapping missing from the declared index, or naming a data product that does
// not exist, refuses with an error — never a panic — and writes no staging task
// at all, even when an earlier mapping was fine: tasks already saved would
// strand the process, because a launched process cannot be relaunched.
func TestStagingRefusesBeforeWritingAnyTask(t *testing.T) {
	ctx, s, product := stagingFixture(t)
	dirProduct, fileProduct := product("/archive/jdoe/db", false), product("/archive/jdoe/query.fasta", true)
	owner := "jdoe"
	bogus := "no-such-product"

	dirType, fileType := appmod.TemplateInputTypeDirectory, appmod.TemplateInputTypeFile
	inTemplate := &appdto.TemplateResponse{Inputs: []appdto.TemplateInputDTO{
		{InputID: "in-db", InputName: "database", InputType: &dirType},
		{InputID: "in-query", InputName: "query", InputType: &fileType},
	}}
	declaredInputs, _ := templateIndex(inTemplate)
	cluster := &computedto.SlurmClusterConfigResponse{SlurmClusterConfigID: "cfg-1"}

	noTasks := func(proc string) {
		t.Helper()
		tasks, err := s.dataStagingTasks.FindByProcessID(ctx, proc)
		if err != nil {
			t.Fatalf("FindByProcessID(%s): %v", proc, err)
		}
		if len(tasks) != 0 {
			t.Errorf("%s: %d staging tasks written, want none", proc, len(tasks))
		}
	}

	foreignIn := &processdto.BatchProcessResponse{InputMappings: []processdto.InputMapping{
		{TemplateInputMappingID: "m-db", TemplateInputID: "in-db", Value: &dirProduct},
		{TemplateInputMappingID: "m-x", TemplateInputID: "in-other", Value: &fileProduct},
	}}
	if err := s.createInputStagingTasks(ctx, "proc-foreign-in", "/scratch/jdoe/run", foreignIn, declaredInputs, cluster, nil); err == nil {
		t.Error("input mapping absent from the declared index was accepted")
	}
	noTasks("proc-foreign-in")

	bogusIn := &processdto.BatchProcessResponse{InputMappings: []processdto.InputMapping{
		{TemplateInputMappingID: "m-db", TemplateInputID: "in-db", Value: &dirProduct},
		{TemplateInputMappingID: "m-query", TemplateInputID: "in-query", Value: &bogus},
	}}
	if err := s.createInputStagingTasks(ctx, "proc-bogus-in", "/scratch/jdoe/run", bogusIn, declaredInputs, cluster, nil); err == nil {
		t.Error("input naming a non-existent data product was accepted")
	}
	noTasks("proc-bogus-in")

	outDirType := appmod.TemplateOutputTypeDirectory
	outTemplate := &appdto.TemplateResponse{Outputs: []appdto.TemplateOutputDTO{
		{OutputID: "out-models", OutputName: "models", OutputType: &outDirType},
	}}
	_, declaredOutputs := templateIndex(outTemplate)

	foreignOut := &processdto.BatchProcessResponse{OutputMappings: []processdto.OutputMapping{
		{TemplateOutputMappingID: "m-1", TemplateOutputID: "out-models", Value: &dirProduct},
		{TemplateOutputMappingID: "m-2", TemplateOutputID: "out-other", Value: &dirProduct},
	}}
	if err := s.createOutputStagingTasks(ctx, "proc-foreign-out", &owner, "/scratch/jdoe/run", foreignOut, declaredOutputs, cluster, nil); err == nil {
		t.Error("output mapping absent from the declared index was accepted")
	}
	noTasks("proc-foreign-out")

	bogusOut := &processdto.BatchProcessResponse{OutputMappings: []processdto.OutputMapping{
		{TemplateOutputMappingID: "m-1", TemplateOutputID: "out-models", Value: &dirProduct},
		{TemplateOutputMappingID: "m-2", TemplateOutputID: "out-models", Value: &bogus},
	}}
	if err := s.createOutputStagingTasks(ctx, "proc-bogus-out", &owner, "/scratch/jdoe/run", bogusOut, declaredOutputs, cluster, nil); err == nil {
		t.Error("output naming a non-existent data product was accepted")
	}
	noTasks("proc-bogus-out")
}

// A LaunchService built without a data product service (as tests build one)
// must refuse a FILE input with an error, not panic, and must still stage
// nothing for a STRING input, which never reads a product.
func TestStagingWithoutDataProductService(t *testing.T) {
	ctx, s, product := stagingFixture(t)
	s.dataProductService = nil
	fileProduct := product("/archive/jdoe/query.fasta", true)

	fileType, strType := appmod.TemplateInputTypeFile, appmod.TemplateInputTypeString
	template := &appdto.TemplateResponse{Inputs: []appdto.TemplateInputDTO{
		{InputID: "in-query", InputName: "query", InputType: &fileType},
		{InputID: "in-note", InputName: "note", InputType: &strType},
	}}
	declaredInputs, _ := templateIndex(template)
	cluster := &computedto.SlurmClusterConfigResponse{SlurmClusterConfigID: "cfg-1"}
	note := "hello"

	fileBatch := &processdto.BatchProcessResponse{InputMappings: []processdto.InputMapping{
		{TemplateInputMappingID: "m-query", TemplateInputID: "in-query", Value: &fileProduct},
	}}
	if err := s.createInputStagingTasks(ctx, "proc-nosvc-file", "/scratch/jdoe/run", fileBatch, declaredInputs, cluster, nil); err == nil {
		t.Error("FILE input without a data product service was accepted")
	}

	strBatch := &processdto.BatchProcessResponse{InputMappings: []processdto.InputMapping{
		{TemplateInputMappingID: "m-note", TemplateInputID: "in-note", Value: &note},
	}}
	if err := s.createInputStagingTasks(ctx, "proc-nosvc-str", "/scratch/jdoe/run", strBatch, declaredInputs, cluster, nil); err != nil {
		t.Errorf("STRING input without a data product service: %v, want nil (nothing to stage)", err)
	}
}
