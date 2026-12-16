// Package generate produces Terraform import blocks and resource definitions
// from live UniFi API data. It is used by the terrifi CLI's generate-imports
// command to bootstrap Terraform state from an existing controller.
package generate

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"text/template"
)

// Attr represents a single key = value pair inside a resource block.
type Attr struct {
	Key     string `json:"key"`
	Value   string `json:"value"`             // HCL-formatted (quoted strings, bare bools, etc.)
	Comment string `json:"comment,omitempty"` // optional inline comment
}

// NestedBlock represents a nested block (like source {}) inside a resource block.
type NestedBlock struct {
	Name       string `json:"name"`
	Attributes []Attr `json:"attributes"`
}

// ResourceBlock represents one import {} + resource {} pair.
type ResourceBlock struct {
	Comment      string        `json:"comment,omitempty"`
	ResourceType string        `json:"resource_type"`
	ResourceName string        `json:"resource_name"`
	ImportID     string        `json:"import_id"`
	Attributes   []Attr        `json:"attributes"`
	Blocks       []NestedBlock `json:"blocks"`
}

// HCL formatting helpers

func HCLString(s string) string {
	return fmt.Sprintf("%q", escapeHCLTemplateMarkers(s))
}

// escapeHCLTemplateMarkers doubles the ${ and %{ sequences that HCL would
// otherwise treat as interpolation or directive markers, so a controller value
// like "Guest ${1+1}" round-trips as that literal name.
func escapeHCLTemplateMarkers(s string) string {
	s = strings.ReplaceAll(s, "${", "$${")
	return strings.ReplaceAll(s, "%{", "%%{")
}

func HCLBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func HCLInt64(v int64) string {
	return fmt.Sprintf("%d", v)
}

func HCLStringList(vals []string) string {
	if len(vals) == 0 {
		return "[]"
	}
	quoted := make([]string, len(vals))
	for i, v := range vals {
		quoted[i] = fmt.Sprintf("%q", escapeHCLTemplateMarkers(v))
	}
	return fmt.Sprintf("[%s]", strings.Join(quoted, ", "))
}

// ToTerraformName converts a display name (e.g. "My Device") to a valid
// Terraform resource name (e.g. "my_device"). Returns "SET_NAME" for empty input.
func ToTerraformName(name string) string {
	if name == "" {
		return "SET_NAME"
	}
	// Lowercase
	s := strings.ToLower(name)
	// Replace non-alphanumeric runs with underscores
	re := regexp.MustCompile(`[^a-z0-9]+`)
	s = re.ReplaceAllString(s, "_")
	// Trim leading/trailing underscores
	s = strings.Trim(s, "_")
	// Must start with a letter or underscore
	if len(s) > 0 && s[0] >= '0' && s[0] <= '9' {
		s = "_" + s
	}
	if s == "" {
		return "SET_NAME"
	}
	return s
}

// DeduplicateNames makes every ResourceName unique by appending _2, _3, etc.
// The suffix advances past names that later blocks already use, so a
// controller name that normalizes to an existing suffixed name cannot collide
// with the generated one.
func DeduplicateNames(blocks []ResourceBlock) {
	// Reserve every base name so a suffix generated for one duplicate never
	// shadows a name another block already uses.
	reserved := make(map[string]bool, len(blocks))
	for _, b := range blocks {
		reserved[b.ResourceName] = true
	}
	used := make(map[string]bool, len(blocks))
	for i := range blocks {
		name := blocks[i].ResourceName
		candidate := name
		for suffix := 2; used[candidate] || (candidate != name && reserved[candidate]); suffix++ {
			candidate = fmt.Sprintf("%s_%d", name, suffix)
		}
		blocks[i].ResourceName = candidate
		used[candidate] = true
	}
}

var blockTemplate = template.Must(template.New("blocks").Parse(`{{- range . }}
{{- if .Comment }}
# {{ .Comment }}
{{ end -}}
import {
  to = {{ .ResourceType }}.{{ .ResourceName }}
  id = "{{ .ImportID }}"
}

resource "{{ .ResourceType }}" "{{ .ResourceName }}" {
{{- range .Attributes }}
{{- if .Comment }}
  {{ .Key }} = {{ .Value }} # {{ .Comment }}
{{- else }}
  {{ .Key }} = {{ .Value }}
{{- end }}
{{- end }}
{{- range .Blocks }}

  {{ .Name }} {
{{- range .Attributes }}
{{- if .Comment }}
    {{ .Key }} = {{ .Value }} # {{ .Comment }}
{{- else }}
    {{ .Key }} = {{ .Value }}
{{- end }}
{{- end }}
  }
{{- end }}
}

{{ end }}`))

// WriteBlocks renders the given ResourceBlocks as HCL to the writer.
func WriteBlocks(w io.Writer, blocks []ResourceBlock) error {
	return blockTemplate.Execute(w, blocks)
}
