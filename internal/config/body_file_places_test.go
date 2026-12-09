package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestBodyFilePlacesParsing(t *testing.T) {
	doc := func(front string) string {
		return "---\n" + front + "\n---\n\n## `edges`\n\n```mermaid\ngraph LR\n  a --- b\n```\n"
	}
	places, err := parseBodyFilePlaces(doc("body_file_places:\n  - /tmp\n  - /var/work/drafts"))
	if err != nil || !reflect.DeepEqual(places, []string{"/tmp", "/var/work/drafts"}) {
		t.Fatal(places, err)
	}
	if places, err := parseBodyFilePlaces(doc("interface_node: a")); err != nil || places != nil {
		t.Fatal("an absent key keeps the defaults", places, err)
	}
	for name, front := range map[string]string{
		"scalar":      "body_file_places: /tmp",
		"empty list":  "body_file_places: []",
		"relative":    "body_file_places:\n  - tmp",
		"root":        "body_file_places:\n  - /",
		"not clean":   "body_file_places:\n  - /tmp/../etc",
		"nested list": "body_file_places:\n  - [/tmp]",
		"too many":    "body_file_places:\n" + strings.Repeat("  - /tmp/x\n", 17),
	} {
		if _, err := parseBodyFilePlaces(doc(front)); err == nil {
			t.Fatalf("%s must be refused", name)
		}
	}
}
