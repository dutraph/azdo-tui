package ui

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// pipelineSpec is the subset of an azure-pipelines.yml we look at to
// build the "run with options" form. We only need the declared
// top-level parameters + stages — nested templates / extends aren't
// expanded here (Azure DevOps's previewRun endpoint can do that
// server-side, but most user-facing pipelines declare these at the
// root and that's enough to give the user the right form fields).
type pipelineSpec struct {
	Parameters []pipelineParam `yaml:"parameters"`
	Stages     []pipelineStage `yaml:"stages"`
}

// pipelineParam mirrors the YAML schema for a single parameter
// declaration. Default/Values are kept as raw yaml.Node so we can
// preserve numbers, booleans and choice lists without forcing a string
// conversion before the user has a chance to override them in the
// form.
type pipelineParam struct {
	Name        string    `yaml:"name"`
	Type        string    `yaml:"type"`        // string | number | boolean | object | step / stage / job (rare)
	DisplayName string    `yaml:"displayName"` // optional pretty label
	Default     yaml.Node `yaml:"default"`
	Values      []string  `yaml:"values"` // for choice-style params
}

// pipelineStage is just the bit we care about — the stage name. Real
// stages have jobs / dependsOn / condition etc., but for the form we
// just need a checklist of names the user can untick.
type pipelineStage struct {
	Stage string `yaml:"stage"`
}

// parsePipelineYAML decodes a YAML pipeline file and returns the
// declared top-level parameters + stages. Unknown sections are
// ignored. Returns an empty spec (not an error) for YAML that
// doesn't declare either — that's normal for simple single-job
// pipelines.
func parsePipelineYAML(raw string) (*pipelineSpec, error) {
	var s pipelineSpec
	if err := yaml.Unmarshal([]byte(raw), &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// defaultParamValue renders a yaml.Node back into a string suitable
// for showing in a textinput. For scalar nodes that's just the
// literal value; for everything else (sequence/mapping) we re-emit
// the original YAML so the user can edit it as YAML if they want.
func defaultParamValue(n yaml.Node) string {
	if n.Kind == 0 {
		return ""
	}
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	out, err := yaml.Marshal(n)
	if err != nil {
		return ""
	}
	// Marshal adds a trailing newline; trim it so it looks clean
	// inside a single-line text input.
	return strings.TrimRight(string(out), "\n")
}
