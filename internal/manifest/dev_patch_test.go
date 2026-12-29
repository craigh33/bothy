package manifest

import (
	"strings"
	"testing"
)

func TestDevelopmentPatch(t *testing.T) {
	const source = `apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec:
  template:
    spec:
      containers:
        - {name: sidecar, image: observer}
        - name: app
          image: web
          env: [{name: MODE, value: local}]
`
	env := []any{object{"name": "URL", "value": "test"}}
	for _, tc := range []struct {
		name, data string
	}{
		{"invalid", "{"},
		{"missing", strings.Replace(source, "name: web", "name: other", 1)},
		{"wrong kind", strings.Replace(source, "Deployment", "StatefulSet", 1)},
		{"duplicate", source + "---\n" + source},
		{"missing container", strings.Replace(source, "name: app", "name: another", 1)},
		{"duplicate container", strings.Replace(source, "name: sidecar", "name: app", 1)},
		{"duplicate variable", strings.Replace(source, "MODE", "URL", 1)},
		{"invalid env", strings.Replace(source, "env: [", "env: {list: [", 1) + "}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DevelopmentPatch(tc.data, "web", "app", env); err == nil {
				t.Fatal("accepted invalid target")
			}
		})
	}
	for _, data := range []string{source, strings.Split(source, "env:")[0]} {
		patches, err := DevelopmentPatch(data, "web", "app", env)
		if err != nil {
			t.Fatal(err)
		}
		patch, _ := patches[0]["patch"].(string)
		if !strings.Contains(patch, "/containers/1/env") || !strings.Contains(patch, `"op":"test"`) ||
			strings.Contains(patch, "sidecar") {
			t.Fatal(patch)
		}
	}
}
