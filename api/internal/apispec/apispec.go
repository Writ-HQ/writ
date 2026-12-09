// Package apispec builds the public API reference: the part of
// openapi/openapi.yaml that another tool may call with a workspace's API
// key, served at GET /v1/openapi.json (decision 0058).
//
// The full spec is the contract between the API and Writ's own web app,
// and describes operations a key can never call (signing in, platform
// administration, the public pages' endpoints). The public reference
// keeps only the operations marked `x-writ-api-key: true`, the schemas
// they use, the webhook payload, and the sections of the introduction
// that matter to an integration.
package apispec

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// publicMark is the extension that marks an operation a key may call.
const publicMark = "x-writ-api-key"

// keptSections are the headings of the spec's introduction that the
// public reference keeps, in the order they appear there. The others are
// about the web app (signing in, versioning of the probes).
var keptSections = []string{
	"API keys",
	"Webhooks",
	"Errors",
	"Packs",
	"Rate limits",
	"Request IDs",
	"Pagination",
	"Naming",
}

// alwaysKept are the schemas kept although no operation refers to them:
// what Writ sends to a webhook endpoint, and the events it may be about.
var alwaysKept = []string{"WebhookPayload", "WebhookEventType"}

// rewrites change sentences of the kept sections that only make sense
// beside the operations a key cannot call. Filter fails if one is no
// longer found, so that the two documents do not drift apart silently.
var rewrites = [][2]string{{
	"may call only the operations marked `x-writ-api-key: true`; any\n  other is",
	"may call only the operations in this reference; any other is",
}}

const intro = `The public API of Writ, for tools that work with a workspace's
data. Every operation here is called with one of the workspace's API keys,
sent as ` + "`Authorization: Bearer writ_...`" + `. Owners and admins make
keys in Settings, API keys.
`

const securityDescription = "A workspace's API key (`writ_...`), made in Settings, API keys."

var methods = []string{"get", "put", "post", "delete", "patch", "head", "options", "trace"}

// Public returns the public reference, built once from the spec the
// server was generated from. Callers must not change it.
var Public = sync.OnceValues(func() (map[string]any, error) {
	return Filter(oapi.Spec)
})

// Filter returns the public part of an OpenAPI document given as YAML.
func Filter(spec []byte) (map[string]any, error) {
	var full map[string]any
	if err := yaml.Unmarshal(spec, &full); err != nil {
		return nil, fmt.Errorf("apispec: read the spec: %w", err)
	}

	out := map[string]any{"openapi": full["openapi"]}

	info, _ := full["info"].(map[string]any)
	description := sections(asString(info["description"]))
	for _, r := range rewrites {
		if !strings.Contains(description, r[0]) {
			return nil, fmt.Errorf("apispec: the introduction no longer says %q", r[0])
		}
		description = strings.ReplaceAll(description, r[0], r[1])
	}
	out["info"] = map[string]any{
		"title":       info["title"],
		"version":     info["version"],
		"description": intro + "\n" + description,
	}
	out["servers"] = []any{map[string]any{"url": "/"}}
	out["security"] = full["security"]

	paths, _ := full["paths"].(map[string]any)
	keptPaths := map[string]any{}
	usedTags := map[string]bool{}
	for path, item := range paths {
		item, _ := item.(map[string]any)
		kept := map[string]any{}
		for _, m := range methods {
			op, ok := item[m].(map[string]any)
			if !ok || op[publicMark] != true {
				continue
			}
			op = withoutKey(op, publicMark)
			for _, tag := range asSlice(op["tags"]) {
				usedTags[asString(tag)] = true
			}
			kept[m] = op
		}
		if len(kept) == 0 {
			continue
		}
		// Path-level keys (parameters, summary) apply to every operation.
		for k, v := range item {
			if !slices.Contains(methods, k) {
				kept[k] = v
			}
		}
		keptPaths[path] = kept
	}
	if len(keptPaths) == 0 {
		return nil, fmt.Errorf("apispec: no operation is marked %s", publicMark)
	}
	out["paths"] = keptPaths

	// The declared tags first, in their order, then those the operations
	// use without declaring.
	var tags []any
	for _, tag := range asSlice(full["tags"]) {
		name := asString(asMap(tag)["name"])
		if usedTags[name] {
			tags = append(tags, tag)
			delete(usedTags, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(usedTags)) {
		tags = append(tags, map[string]any{"name": name})
	}
	out["tags"] = tags

	components, _ := full["components"].(map[string]any)
	kept, err := reachable(components, keptPaths)
	if err != nil {
		return nil, err
	}
	schemes := map[string]any{}
	for name, scheme := range asMap(components["securitySchemes"]) {
		scheme := withoutKey(asMap(scheme), "description")
		scheme["description"] = securityDescription
		schemes[name] = scheme
	}
	kept["securitySchemes"] = schemes
	out["components"] = kept

	return out, nil
}

// sections returns the kept sections of the spec's introduction, each with
// its heading.
func sections(description string) string {
	parts := strings.Split(description, "\n## ")
	var b strings.Builder
	for _, want := range keptSections {
		for _, part := range parts[1:] {
			heading, _, _ := strings.Cut(part, "\n")
			if strings.TrimSpace(heading) == want {
				b.WriteString("## " + strings.TrimRight(part, "\n") + "\n\n")
			}
		}
	}
	return b.String()
}

// reachable returns the components that the kept paths refer to, directly
// or through other components, plus alwaysKept and what they refer to.
func reachable(components map[string]any, paths map[string]any) (map[string]any, error) {
	kept := map[string]any{}
	var queue []string
	add := func(node any) { queue = append(queue, refs(node)...) }
	add(paths)
	for _, name := range alwaysKept {
		queue = append(queue, "#/components/schemas/"+name)
	}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		kind, name, ok := strings.Cut(strings.TrimPrefix(ref, "#/components/"), "/")
		if !ok || !strings.HasPrefix(ref, "#/components/") {
			return nil, fmt.Errorf("apispec: unexpected reference %q", ref)
		}
		section := asMap(kept[kind])
		if section == nil {
			section = map[string]any{}
			kept[kind] = section
		}
		if _, done := section[name]; done {
			continue
		}
		value, ok := asMap(components[kind])[name]
		if !ok {
			return nil, fmt.Errorf("apispec: %s refers to nothing", ref)
		}
		section[name] = value
		add(value)
	}
	return kept, nil
}

// refs returns every $ref in node.
func refs(node any) []string {
	var out []string
	switch n := node.(type) {
	case map[string]any:
		for k, v := range n {
			if s, ok := v.(string); ok && k == "$ref" {
				out = append(out, s)
				continue
			}
			out = append(out, refs(v)...)
		}
	case []any:
		for _, v := range n {
			out = append(out, refs(v)...)
		}
	}
	return out
}

func withoutKey(m map[string]any, key string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k != key {
			out[k] = v
		}
	}
	return out
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
