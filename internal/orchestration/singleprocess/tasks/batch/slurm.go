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
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/flosch/pongo2/v6"

	appmodel "github.com/apache/airavata/api/application/model"
	computemodel "github.com/apache/airavata/api/compute/model"
	model "github.com/apache/airavata/api/process/model"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	ssh "github.com/apache/airavata/internal/ssh"
)

const slurmScriptTemplate = `#!/bin/bash
#SBATCH --job-name={{ job_name }}
#SBATCH --chdir={{ work_dir }}
#SBATCH --output={{ stdout_file }}
#SBATCH --error={{ stderr_file }}
#SBATCH --time={{ wall_time }}
#SBATCH --mail-user={{ mail_user }}
#SBATCH --mail-type=BEGIN,END,FAIL,REQUEUE,INVALID_DEPEND,STAGE_OUT,TIME_LIMIT,TIME_LIMIT_90,TIME_LIMIT_80,TIME_LIMIT_50
{% if account %}
#SBATCH --account={{ account }}
{% endif %}
{% if partition %}
#SBATCH --partition={{ partition }}
{% endif %}
{% if nodes %}
#SBATCH --nodes={{ nodes }}
{% endif %}
{% if ntasks %}
#SBATCH --ntasks={{ ntasks }}
{% endif %}
{% if ntasks_per_node %}
#SBATCH --ntasks-per-node={{ ntasks_per_node }}
{% endif %}
{% if cpus_per_task %}
#SBATCH --cpus-per-task={{ cpus_per_task }}
{% elif cpus %}
#SBATCH --cpus-per-task={{ cpus }}
{% endif %}
{% if mem %}
#SBATCH --mem={{ mem }}
{% endif %}
{% if mem_per_cpu %}
#SBATCH --mem-per-cpu={{ mem_per_cpu }}
{% endif %}
{% if gres %}
#SBATCH --gres={{ gres }}
{% endif %}
{% if gpus %}
#SBATCH --gpus={{ gpus }}
{% endif %}
{% if gpus_per_node %}
#SBATCH --gpus-per-node={{ gpus_per_node }}
{% endif %}
{% if mem_per_gpu %}
#SBATCH --mem-per-gpu={{ mem_per_gpu }}
{% endif %}
{% if cpus_per_gpu %}
#SBATCH --cpus-per-gpu={{ cpus_per_gpu }}
{% endif %}
{% if constraints %}
#SBATCH --constraint={{ constraints }}
{% endif %}
{% if qos %}
#SBATCH --qos={{ qos }}
{% endif %}
{% if exclude %}
#SBATCH --exclude={{ exclude }}
{% endif %}

echo "Airavata process {{ process_id }} starting on $(hostname) at $(date)"
cd {{ work_dir_quoted }} || exit 1
{% if link_env_file %}
. {{ link_env_file_quoted }} || exit 1
{% endif %}

{{ run_section }}
airavata_status=$?

echo "Airavata process {{ process_id }} finished at $(date) with exit status ${airavata_status}"
exit ${airavata_status}
`

// buildSlurmScript renders the submission script for one run.
func buildSlurmScript(
	process *model.Process,
	deployment *appmodel.BatchDeployment,
	template *appmodel.Template,
	clusterConfig *computemodel.SlurmClusterConfig,
	globalJobConfigs *execution.GlobalJobConfigs,
) (string, error) {
	batchProcess := process.BatchProcess

	jobConfig := batchProcess.BatchJobConfig
	if jobConfig == nil {
		jobConfig = deployment.DefaultBatchJobConfig
	}
	if jobConfig == nil {
		return "", fmt.Errorf("process %s names no batch job config and deployment %s declares no default",
			process.ID, deployment.ID)
	}

	workDir, err := workDirFor(batchProcess, clusterConfig, process.ID)
	if err != nil {
		return "", err
	}

	inputs, err := inputValues(batchProcess, template, workDir)
	if err != nil {
		return "", err
	}
	outputs := outputPaths(batchProcess, template, workDir)

	jobName := process.ID

	ctx := pongo2.Context{
		"process_id": process.ID,
		"job_name":   jobName,
		"work_dir":   workDir,
		// The same directory as a shell word. An SBATCH directive is not shell and must
		// carry the path bare, but the cd in the body is, and a work root with a space
		// in it would otherwise become two arguments.
		"work_dir_quoted": ssh.ShellQuote(workDir),
		"stdout_file":     path.Join(workDir, "stdout.txt"),
		"stderr_file":     path.Join(workDir, "stderr.txt"),
		"wall_time":       slurmWallTime(jobConfig.WallTimeMinutes),
		"account":         strings.TrimSpace(jobConfig.Allocation),
		"partition":       optional(jobConfig.Partition),
		"mail_user":       globalJobConfigs.MailUser,

		"nodes":           optional(jobConfig.Nodes),
		"ntasks":          optional(jobConfig.Ntasks),
		"ntasks_per_node": optional(jobConfig.NtasksPerNode),
		"cpus":            optional(jobConfig.CPUs),
		"cpus_per_task":   optional(jobConfig.CPUsPerTask),
		"mem":             optional(jobConfig.Mem),
		"mem_per_cpu":     optional(jobConfig.MemPerCPU),
		"gres":            optional(jobConfig.Gres),
		"gpus":            optional(jobConfig.GPUs),
		"gpus_per_node":   optional(jobConfig.GPUsPerNode),
		"mem_per_gpu":     optional(jobConfig.MemPerGPU),
		"cpus_per_gpu":    optional(jobConfig.CPUsPerGPU),
		"constraints":     optional(jobConfig.Constraints),
		"qos":             optional(jobConfig.QOS),
		"exclude":         hostList(jobConfig.Exclude),

		"inputs":  inputs,
		"outputs": outputs,
	}

	// A directive is one line, so a value carrying a newline would not extend the
	// directive — it would start a fresh line in the script that Slurm or the shell
	// reads as something else entirely. The values interpolated into the #SBATCH block
	// are checked here rather than escaped, because none of them has any business
	// spanning lines.
	for _, key := range []string{"job_name", "work_dir", "stdout_file", "stderr_file",
		"wall_time", "account", "partition", "gres", "constraints", "qos", "mem", "mem_per_cpu",
		"mem_per_gpu", "cpus_per_gpu"} {
		if value, ok := ctx[key].(string); ok && strings.ContainsAny(value, "\r\n") {
			return "", fmt.Errorf("process %s: %s contains a line break, which cannot be written into an SBATCH directive", process.ID, key)
		}
	}

	// The run section is the deployment's own Jinja, expanded against the same context
	// the script is. It is rendered first and handed to the script as a plain value, so
	// that a value a user supplied for an input is never itself re-read as template
	// source.
	runSection, err := renderJinja("run section of deployment "+deployment.ID, deployment.SlurmRunSection, ctx)
	if err != nil {
		return "", err
	}
	ctx["run_section"] = strings.TrimRight(runSection, "\n")

	return renderJinja("slurm script for process "+process.ID, slurmScriptTemplate, ctx)
}

func renderJinja(name, source string, ctx pongo2.Context) (string, error) {
	tpl, err := pongo2.FromString("{% autoescape off %}" + source + "{% endautoescape %}")
	if err != nil {
		return "", fmt.Errorf("parsing %s: %w", name, err)
	}
	tpl.Options.TrimBlocks = true
	tpl.Options.LStripBlocks = true

	var out bytes.Buffer
	if err := tpl.ExecuteWriter(ctx, &out); err != nil {
		return "", fmt.Errorf("rendering %s: %w", name, err)
	}
	return out.String(), nil
}

func workDirFor(batch *model.BatchJobProcess, clusterConfig *computemodel.SlurmClusterConfig, processID string) (string, error) {
	root := ""
	if batch.BaseWorkDir != nil {
		root = strings.TrimSpace(*batch.BaseWorkDir)
	}
	if root == "" && clusterConfig != nil {
		root = strings.TrimSpace(clusterConfig.WorkRoot)
	}
	if root == "" {
		return "", fmt.Errorf("process %s has no base work dir and its cluster config declares no work root", processID)
	}
	return path.Join(root, processID), nil
}

func slurmWallTime(minutes int64) string {
	if minutes <= 0 {
		minutes = 1
	}
	days := minutes / (24 * 60)
	hours := (minutes % (24 * 60)) / 60
	mins := minutes % 60
	if days > 0 {
		return fmt.Sprintf("%d-%02d:%02d:00", days, hours, mins)
	}
	return fmt.Sprintf("%02d:%02d:00", hours, mins)
}

// InputValues maps each declared input name to what the run section should see for it.
//
// Mapping:
//   - File and directory inputs are mapped to where launch stages them: the input's name
//     under the work directory. Their value is a data product id, not a path.
//   - File list inputs are mapped to one path per element under the work directory,
//     named <input name>_<index>, which is where launch stages each element.
//   - Scalar inputs are mapped to their literal values, using the default value if no explicit value is provided.
//
// Example: ['input name'] -> ['/work/dir/input name'] for file inputs, or the literal value for scalar inputs.
func inputValues(batchProcess *model.BatchJobProcess, template *appmodel.Template, workDir string) (map[string][]string, error) {
	templateInputMap := map[string]*appmodel.TemplateInput{}
	if template != nil {
		for i := range template.Inputs {
			templateInputMap[template.Inputs[i].ID] = &template.Inputs[i]
		}
	}

	out := map[string][]string{}
	for _, mapping := range batchProcess.InputMappings {
		if mapping == nil || mapping.TemplateInputID == nil {
			continue
		}
		declared, ok := templateInputMap[*mapping.TemplateInputID]
		if !ok || declared.InputName == nil {
			continue
		}
		name := *declared.InputName
		value := mapping.Value
		if value == nil && declared.DefaultValue != nil {
			value = declared.DefaultValue
		}
		rendered, err := mappingValue(value)
		if err != nil {
			return nil, fmt.Errorf("input %s: %w", name, err)
		}

		// Because file and directory input are staged with the name of the input,
		// we map them to the corresponding path under the work directory.
		if t := *declared.InputType; t == appmodel.TemplateInputTypeFile || t == appmodel.TemplateInputTypeDirectory {
			out[name] = []string{path.Join(workDir, name)}
			continue
		}

		// For file list inputs, we also map them to the corresponding path under the work directory.
		if t := *declared.InputType; t == appmodel.TemplateInputTypeFileList {
			for i := range rendered {
				rendered[i] = path.Join(workDir, name+"_"+strconv.Itoa(i))
			}
			out[name] = rendered
			continue
		}
		// Later, support more complex input types such as lists or nested structures.
		out[name] = rendered
	}
	return out, nil
}

// OutputPaths maps each declared output name to where the job is expected to leave it.
// The convention is the same one the staging tasks collect from: the output's name,
// directly under the run's work directory.
// Example: ['output name'] -> '/work/dir/output path'
func outputPaths(batchProcess *model.BatchJobProcess, template *appmodel.Template, workDir string) map[string]string {
	byID := map[string]*appmodel.TemplateOutput{}
	if template != nil {
		for i := range template.Outputs {
			byID[template.Outputs[i].ID] = &template.Outputs[i]
		}
	}

	out := map[string]string{}
	for _, mapping := range batchProcess.OutputMappings {
		if mapping == nil || mapping.TemplateOutputID == nil {
			continue
		}
		declared, ok := byID[*mapping.TemplateOutputID]
		if !ok || declared.OutputName == nil {
			continue
		}
		out[*declared.OutputName] = path.Join(workDir, *declared.OutputName)
	}
	return out
}

// mappingKind classifies how a mapping value document is read.
type mappingKind int

const (
	mappingAbsent mappingKind = iota // carries no value: nil raw, {}, {"value":null}
	mappingText                      // used verbatim: bare text, empty text, invalid JSON
	mappingItems                     // {"value":…}, {"values":[…]}, or bare […]
)

type parsedMapping struct {
	kind  mappingKind
	text  string
	items []any
}

// parseMapping reads a mapping value document once, the way mappingValue renders it.
func parseMapping(raw *string) parsedMapping {
	if raw == nil {
		return parsedMapping{kind: mappingAbsent}
	}
	text := strings.TrimSpace(*raw)
	if text == "" {
		return parsedMapping{kind: mappingText, text: text}
	}

	switch text[0] {
	case '[':
		var items []any
		if err := decodeJSON(text, &items); err != nil {
			return parsedMapping{kind: mappingText, text: text}
		}
		return parsedMapping{kind: mappingItems, items: items}

	case '{':
		var doc struct {
			Value  any   `json:"value"`
			Values []any `json:"values"`
		}
		if err := decodeJSON(text, &doc); err != nil {
			return parsedMapping{kind: mappingText, text: text}
		}
		if len(doc.Values) > 0 { // If the mapping contains multiple values, return them as a slice.
			return parsedMapping{kind: mappingItems, items: doc.Values}
		}
		if doc.Value != nil {
			return parsedMapping{kind: mappingItems, items: []any{doc.Value}}
		}
		if doc.Values != nil { // An explicit empty list carries no value, like {}.
			return parsedMapping{kind: mappingItems, items: doc.Values}
		}
		return parsedMapping{kind: mappingAbsent}
	}

	return parsedMapping{kind: mappingText, text: text}
}

func mappingValue(raw *string) ([]string, error) {
	parsed := parseMapping(raw)
	switch parsed.kind {
	case mappingAbsent:
		return nil, nil
	case mappingItems:
		return stringify(parsed.items), nil
	default:
		return []string{parsed.text}, nil
	}
}

// MappingHasValue reports whether a mapping value carries anything at all, judged the
// way it will be read by mappingValue: a {"value": …} document needs a non-blank
// value, a {"values": […]} document (or a bare […]) needs a non-blank element, and
// anything else — a FILE input's bare data-product id, or text that is not JSON,
// which the submission task uses verbatim — counts as given when non-blank. This is
// stricter than len(mappingValue(raw)) > 0: mappingValue renders {"value":""} as one
// blank string, which carries no value. Launch uses it to refuse a required input
// before any task is written.
func MappingHasValue(raw *string) bool {
	parsed := parseMapping(raw)
	switch parsed.kind {
	case mappingItems:
		return anyNonBlank(parsed.items)
	case mappingText:
		return strings.TrimSpace(parsed.text) != ""
	default:
		return false
	}
}

// anyNonBlank reports whether at least one list element carries a value: a blank
// string, null, or an empty container carries none; anything else (a number or
// boolean included) does. Nested containers are judged by their contents, so
// {"value":[]} and {"values":[{"a":""}]} carry nothing.
func anyNonBlank(items []any) bool {
	for _, item := range items {
		if itemHasValue(item) {
			return true
		}
	}
	return false
}

func itemHasValue(item any) bool {
	switch v := item.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(v) != ""
	case []any:
		return anyNonBlank(v)
	case map[string]any:
		for _, e := range v {
			if itemHasValue(e) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// decodeJSON reads text into v with numbers kept as the text they were written with, so
// an integer count does not come back through float64 as 1e+06.
func decodeJSON(text string, v any) error {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	return decoder.Decode(v)
}

func stringify(items []any) []string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, fmt.Sprint(item))
	}
	return parts
}

// hostList renders a node list for --exclude. A person typing one may separate the
// names with spaces, commas or line breaks, but Slurm takes one comma-separated list
// with no blanks in it, so every run of separators becomes one comma. A bracketed
// range such as gpu[03-05,07] keeps its own commas.
func hostList(p *string) string {
	if p == nil {
		return ""
	}
	parts := strings.FieldsFunc(*p, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
	return strings.Join(parts, ",")
}

// optional renders a pointer field for the template: the empty string when it is unset,
// which is what the {% if %} guards read as "the run asked for nothing here", and the
// value otherwise. Everything becomes a string so that an explicit zero is still
// distinguishable from an absent value.
func optional[T any](p *T) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(*p))
}
