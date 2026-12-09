package config

import (
	"errors"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// parseBodyFilePlaces reads the optional body_file_places list from the selected
// configuration only. An empty result means the built-in default places apply.
func parseBodyFilePlaces(content string) ([]string, error) {
	lines := strings.Split(content, "\n")
	start, end, ok, err := frontmatterBounds(lines)
	if err != nil || !ok {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines[start+1:end], "\n")+"\n"), &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	list := mappingValue(doc.Content[0], "body_file_places")
	if list == nil {
		return nil, nil
	}
	if list.Kind != yaml.SequenceNode || len(list.Content) == 0 || len(list.Content) > 16 {
		return nil, errors.New("body_file_places must be a list of 1 to 16 absolute directories")
	}
	places := make([]string, 0, len(list.Content))
	for _, item := range list.Content {
		if item.Kind != yaml.ScalarNode || !filepath.IsAbs(item.Value) || filepath.Clean(item.Value) != item.Value || item.Value == "/" {
			return nil, errors.New("body_file_places entries must be clean absolute directories other than /")
		}
		places = append(places, item.Value)
	}
	return places, nil
}
