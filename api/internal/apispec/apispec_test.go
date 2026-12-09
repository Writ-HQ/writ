package apispec

import (
	"encoding/json"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func operations(doc map[string]any) map[string]map[string]any {
	ops := map[string]map[string]any{}
	for path, item := range asMap(doc["paths"]) {
		for _, m := range methods {
			if op, ok := asMap(item)[m].(map[string]any); ok {
				ops[strings.ToUpper(m)+" "+path] = op
			}
		}
	}
	return ops
}

// The reference holds exactly the operations marked for keys, without the
// mark, and nothing a key cannot call.
func TestPublicHoldsTheMarkedOperations(t *testing.T) {
	var full map[string]any
	if err := yaml.Unmarshal(oapi.Spec, &full); err != nil {
		t.Fatal(err)
	}
	doc, err := Public()
	if err != nil {
		t.Fatal(err)
	}

	kept := operations(doc)
	for name, op := range operations(full) {
		_, inPublic := kept[name]
		if marked := op[publicMark] == true; marked != inPublic {
			t.Errorf("%s: marked %v, in the reference %v", name, marked, inPublic)
		}
	}
	if len(kept) < 40 {
		t.Errorf("the reference has %d operations, want the 40 or more marked", len(kept))
	}
	for name, op := range kept {
		if _, ok := op[publicMark]; ok {
			t.Errorf("%s still carries %s", name, publicMark)
		}
		if !strings.Contains(name, "{tenant_id}") {
			t.Errorf("%s is not a workspace's operation", name)
		}
	}
}

// Every reference resolves, the webhook payload is there, and nothing of
// the web app's own leaks into the text.
func TestPublicIsSelfContained(t *testing.T) {
	doc, err := Public()
	if err != nil {
		t.Fatal(err)
	}
	components := asMap(doc["components"])
	for _, ref := range refs(doc) {
		kind, name, _ := strings.Cut(strings.TrimPrefix(ref, "#/components/"), "/")
		if _, ok := asMap(components[kind])[name]; !ok {
			t.Errorf("%s does not resolve", ref)
		}
	}
	for _, name := range []string{"WebhookPayload", "WebhookEventType", "Error", "PageInfo", "Person"} {
		if _, ok := asMap(components["schemas"])[name]; !ok {
			t.Errorf("schema %s is missing", name)
		}
	}
	// Schemas only the web app's own operations use are gone.
	for _, name := range []string{"Me", "APIKey", "Webhook", "Invitation", "Export"} {
		if _, ok := asMap(components["schemas"])[name]; ok {
			t.Errorf("schema %s is in the reference", name)
		}
	}

	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, internal := range []string{"x-writ-api-key", "identity provider", "/v1/me", "/v1/admin", "/healthz", "localhost"} {
		if strings.Contains(text, internal) {
			t.Errorf("the reference mentions %q", internal)
		}
	}
	description := asString(asMap(doc["info"])["description"])
	for _, heading := range keptSections {
		if !strings.Contains(description, "\n## "+heading+"\n") {
			t.Errorf("the introduction has no %q section", heading)
		}
	}
	if strings.Contains(description, "## Authentication") {
		t.Error("the introduction explains signing in")
	}
}

func TestFilterRefusesBrokenSpecs(t *testing.T) {
	for name, spec := range map[string]string{
		"not yaml":    "{",
		"no marks":    "openapi: 3.1.0\ninfo: {title: t, version: '1', description: \"x\\n## API keys\\nmay call only the operations marked `x-writ-api-key: true`; any\\n  other is\"}\npaths:\n  /a:\n    get: {}\n",
		"missing ref": "openapi: 3.1.0\ninfo: {title: t, version: '1', description: \"x\\n## API keys\\nmay call only the operations marked `x-writ-api-key: true`; any\\n  other is\"}\npaths:\n  /a:\n    get: {x-writ-api-key: true, responses: {'200': {$ref: '#/components/responses/Nope'}}}\ncomponents: {schemas: {WebhookPayload: {}, WebhookEventType: {}}}\n",
		"no rewrite":  "openapi: 3.1.0\ninfo: {title: t, version: '1', description: x}\npaths:\n  /a:\n    get: {x-writ-api-key: true}\n",
	} {
		if _, err := Filter([]byte(spec)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
