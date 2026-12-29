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

package batch

import (
	"strings"
	"testing"

	appmodel "github.com/apache/airavata/api/application/model"
	computemodel "github.com/apache/airavata/api/compute/model"
	model "github.com/apache/airavata/api/process/model"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
)

func ptr[T any](v T) *T { return &v }

// scriptFixture builds a run with one file input, one scalar input and one output,
// deployed against a run section that addresses all three by name.
func scriptFixture() (*model.Process, *appmodel.BatchDeployment, *appmodel.Template, *computemodel.SlurmClusterConfig) {
	template := &appmodel.Template{
		ID: "tpl-1",
		Inputs: []appmodel.TemplateInput{
			{ID: "in-file", InputName: ptr("protein"), InputType: ptr(appmodel.TemplateInputTypeFile)},
			{ID: "in-scalar", InputName: ptr("iterations"), InputType: ptr(appmodel.TemplateInputTypeInteger)},
			{ID: "in-array", InputName: ptr("files"), InputType: ptr(appmodel.TemplateInputTypeFileList)},
			{ID: "in-absolute", InputName: ptr("absolute"), InputType: ptr(appmodel.TemplateInputTypeFile)},
		},
		Outputs: []appmodel.TemplateOutput{
			{ID: "out-file", OutputName: ptr("structure.pdb"), OutputType: ptr(appmodel.TemplateOutputTypeFile)},
		},
	}

	deployment := &appmodel.BatchDeployment{
		ID:         "dep-1",
		TemplateID: ptr("tpl-1"),
		SlurmRunSection: "module load alphafold\n" +
			"run_fold --in {{ inputs.protein[0] }} --iterations {{ inputs.iterations[0] }} " +
			"--files {{ inputs.files[0] }} {{ inputs.files[1] }} {{ inputs.files[2] }} " +
			"--absolute {{ inputs.absolute[0] }} " +
			"--out {{ outputs[\"structure.pdb\"] }}",
		DefaultBatchJobConfig: &appmodel.BatchJobConfig{ID: "cfg-default", WallTimeMinutes: 10, Allocation: "unused"},
	}

	process := &model.Process{
		ID:          "proc-1",
		ProcessType: ptr(model.ProcessTypeBatchJob),
		BatchProcess: &model.BatchJobProcess{
			ID:                   "batch-1",
			DeploymentID:         ptr("dep-1"),
			SlurmClusterConfigID: "cfg-1",
			BatchJobConfig: &appmodel.BatchJobConfig{
				ID:              "cfg-run",
				Nodes:           ptr(int32(2)),
				CPUsPerTask:     ptr(int32(8)),
				Mem:             ptr("64G"),
				GPUs:            ptr(int32(4)),
				WallTimeMinutes: 1500,
				Allocation:      "alloc-123",
				Partition:       ptr("gpu"),
			},
			InputMappings: []*model.TemplateInputMapping{
				{TemplateInputID: ptr("in-file"), Value: ptr("data-product-9")},
				{TemplateInputID: ptr("in-scalar"), Value: ptr(`{"value": 300}`)},
				{TemplateInputID: ptr("in-array"), Value: ptr(`["file1", "file2", "file3"]`)},
				{TemplateInputID: ptr("in-absolute"), Value: ptr("/absolute/path/to/file")},
			},
			OutputMappings: []*model.TemplateOutputMapping{
				{TemplateOutputID: ptr("out-file"), Value: ptr("data-product-10")},
			},
		},
	}

	clusterConfig := &computemodel.SlurmClusterConfig{ID: "cfg-1", WorkRoot: "/scratch/airavata", LoginUser: "jdoe"}

	return process, deployment, template, clusterConfig
}

func TestBuildSlurmScript(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()

	cfg := execution.GlobalJobConfigs{
		MailUser: "airavata@example.com",
	}

	script, err := buildSlurmScript(process, deployment, template, clusterConfig, &cfg)
	if err != nil {
		t.Fatalf("buildSlurmScript: %v", err)
	}

	want := []string{
		"#!/bin/bash",
		"#SBATCH --job-name=proc-1",
		"#SBATCH --chdir=/scratch/airavata/proc-1",
		"#SBATCH --output=/scratch/airavata/proc-1/stdout.txt",
		"#SBATCH --error=/scratch/airavata/proc-1/stderr.txt",
		"#SBATCH --time=1-01:00:00",
		"#SBATCH --mail-user=airavata@example.com",
		"#SBATCH --mail-type=BEGIN,END,FAIL,REQUEUE,INVALID_DEPEND,STAGE_OUT,TIME_LIMIT,TIME_LIMIT_90,TIME_LIMIT_80,TIME_LIMIT_50",
		"#SBATCH --account=alloc-123",
		"#SBATCH --partition=gpu",
		"#SBATCH --nodes=2",
		"#SBATCH --cpus-per-task=8",
		"#SBATCH --mem=64G",
		"#SBATCH --gpus=4",
		"module load alphafold",
		// File inputs are where launch stages them, named after the input, whatever
		// their mapping holds (a data product id).
		"run_fold --in /scratch/airavata/proc-1/protein --iterations 300 " +
			"--files /scratch/airavata/proc-1/files_0 /scratch/airavata/proc-1/files_1 /scratch/airavata/proc-1/files_2 " +
			"--absolute /scratch/airavata/proc-1/absolute --out /scratch/airavata/proc-1/structure.pdb",
	}
	for _, line := range want {
		if !strings.Contains(script, line) {
			t.Errorf("script is missing %q\n---\n%s", line, script)
		}
	}

	// A resource the run did not ask for leaves no directive behind, and no blank line
	// where one would have been.
	for _, unwanted := range []string{"--ntasks", "--mem-per-cpu", "--gres", "--constraint", "--qos", "--exclude", "\n\n\n"} {
		if strings.Contains(script, unwanted) {
			t.Errorf("script should not contain %q\n---\n%s", unwanted, script)
		}
	}
}

// The run's own resource request is what a job is submitted with; the deployment's
// default stands in only when the run carries none.
func TestBuildSlurmScriptFallsBackToDeploymentConfig(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()
	process.BatchProcess.BatchJobConfig = nil
	deployment.DefaultBatchJobConfig.Allocation = "alloc-default"

	cfg := execution.GlobalJobConfigs{
		MailUser: "airavata@example.com",
	}

	script, err := buildSlurmScript(process, deployment, template, clusterConfig, &cfg)
	if err != nil {
		t.Fatalf("buildSlurmScript: %v", err)
	}
	if !strings.Contains(script, "#SBATCH --account=alloc-default") {
		t.Errorf("expected the deployment's default allocation\n---\n%s", script)
	}
	if !strings.Contains(script, "#SBATCH --time=00:10:00") {
		t.Errorf("expected the deployment's default wall time\n---\n%s", script)
	}
}

// A base work dir on the run overrides the cluster config's work root, and the process
// id still separates one run's directory from another's.
func TestBuildSlurmScriptHonoursBaseWorkDir(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()
	process.BatchProcess.BaseWorkDir = ptr("/projects/fold")

	cfg := execution.GlobalJobConfigs{
		MailUser: "airavata@example.com",
	}

	script, err := buildSlurmScript(process, deployment, template, clusterConfig, &cfg)
	if err != nil {
		t.Fatalf("buildSlurmScript: %v", err)
	}
	if !strings.Contains(script, "#SBATCH --chdir=/projects/fold/proc-1") {
		t.Errorf("expected the run's own work dir\n---\n%s", script)
	}
}

// A value a user supplied is a value, not template source: a run section is expanded
// once, and what an input carries is never read as Jinja of its own.
func TestBuildSlurmScriptDoesNotReexpandInputValues(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()
	process.BatchProcess.InputMappings[1].Value = ptr(`{"value": "{{ account }}"}`)

	cfg := execution.GlobalJobConfigs{
		MailUser: "airavata@example.com",
	}

	script, err := buildSlurmScript(process, deployment, template, clusterConfig, &cfg)
	if err != nil {
		t.Fatalf("buildSlurmScript: %v", err)
	}
	if !strings.Contains(script, "--iterations {{ account }}") {
		t.Errorf("expected the input value verbatim\n---\n%s", script)
	}
}

func TestSlurmWallTime(t *testing.T) {
	cases := map[int64]string{
		0:    "00:01:00",
		45:   "00:45:00",
		60:   "01:00:00",
		1500: "1-01:00:00",
		2880: "2-00:00:00",
	}
	for minutes, want := range cases {
		if got := slurmWallTime(minutes); got != want {
			t.Errorf("slurmWallTime(%d) = %q, want %q", minutes, got, want)
		}
	}
}

func TestMappingValue(t *testing.T) {
	cases := []struct {
		raw  *string
		want []string
	}{
		{nil, nil},
		{ptr("data-product-9"), []string{"data-product-9"}},
		{ptr(`{"value": "/scratch/in.fasta"}`), []string{"/scratch/in.fasta"}},
		{ptr(`{"value": 1000000}`), []string{"1000000"}},
		{ptr(`{"values": ["a", "b"]}`), []string{"a", "b"}},
		{ptr(`["a", "b"]`), []string{"a", "b"}},
		{ptr(`[]`), []string{}},
		{ptr(`{"values":[]}`), []string{}},
		// An empty values list does not shadow a present value.
		{ptr(`{"values":[],"value":"x"}`), []string{"x"}},
		{ptr(`{not json`), []string{`{not json`}},
		{ptr(`[not json`), []string{`[not json`}},
	}
	for _, c := range cases {
		got, err := mappingValue(c.raw)
		if err != nil {
			t.Fatalf("mappingValue: %v", err)
		}
		if !equalSlices(got, c.want) {
			t.Errorf("mappingValue(%v) = %q, want %q", c.raw, got, c.want)
		}
	}
}

func equalSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A directive is one line, so a value that would break out of it is refused rather
// than written into the script.
func TestBuildSlurmScriptRejectsLineBreaks(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()
	process.BatchProcess.BaseWorkDir = ptr("/projects/fold\n#SBATCH --account=someone-else")
	cfg := execution.GlobalJobConfigs{
		MailUser: "airavata@example.com",
	}

	if _, err := buildSlurmScript(process, deployment, template, clusterConfig, &cfg); err == nil {
		t.Fatal("expected a work dir spanning lines to be refused")
	}
}

// A QOS on the run's resource request becomes a --qos directive.
func TestBuildSlurmScriptQOS(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()
	qos := "high"
	process.BatchProcess.BatchJobConfig.QOS = &qos

	script, err := buildSlurmScript(process, deployment, template, clusterConfig, &execution.GlobalJobConfigs{})
	if err != nil {
		t.Fatalf("buildSlurmScript: %v", err)
	}
	if !strings.Contains(script, "#SBATCH --qos=high\n") {
		t.Errorf("script is missing the qos directive\n---\n%s", script)
	}
}

// Nodes to exclude become one --exclude directive, with whatever separators the person
// typed turned into the single comma-separated list Slurm reads.
func TestBuildSlurmScriptExclude(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()
	exclude := " node01, node02\ngpu[03-05,07]  node09 ,"
	process.BatchProcess.BatchJobConfig.Exclude = &exclude

	script, err := buildSlurmScript(process, deployment, template, clusterConfig, &execution.GlobalJobConfigs{})
	if err != nil {
		t.Fatalf("buildSlurmScript: %v", err)
	}
	if !strings.Contains(script, "#SBATCH --exclude=node01,node02,gpu[03-05,07],node09\n") {
		t.Errorf("script is missing the exclude directive\n---\n%s", script)
	}
}

// An exclude list of nothing but separators asks for nothing.
func TestBuildSlurmScriptBlankExclude(t *testing.T) {
	process, deployment, template, clusterConfig := scriptFixture()
	exclude := " , \n"
	process.BatchProcess.BatchJobConfig.Exclude = &exclude

	script, err := buildSlurmScript(process, deployment, template, clusterConfig, &execution.GlobalJobConfigs{})
	if err != nil {
		t.Fatalf("buildSlurmScript: %v", err)
	}
	if strings.Contains(script, "--exclude") {
		t.Errorf("script should not carry an exclude directive\n---\n%s", script)
	}
}
