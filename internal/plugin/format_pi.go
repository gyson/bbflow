package plugin

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// piEfforts are the thinking levels of pi. The output of `pi --list-models` tells only
// whether a model thinks, so each model that thinks gets all of them.
var piEfforts = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// parsePiModels reads the table of `pi --list-models`. The header names the columns.
// A model ID is the provider and the model, such as "openai/gpt-6-luna".
func parsePiModels(output []byte) (Catalog, error) {
	catalog := Catalog{Models: []Model{}}
	provider, model, thinking := -1, -1, -1
	for line := range strings.Lines(string(output)) {
		fields := strings.Fields(line)
		if provider < 0 {
			if slices.Contains(fields, "provider") && slices.Contains(fields, "model") && slices.Contains(fields, "thinking") {
				provider, model, thinking = slices.Index(fields, "provider"), slices.Index(fields, "model"), slices.Index(fields, "thinking")
			}
			continue
		}
		if len(fields) <= max(provider, model, thinking) {
			continue
		}
		id := fields[provider] + "/" + fields[model]
		if !ValidModelName(id) || slices.ContainsFunc(catalog.Models, func(m Model) bool { return m.ID == id }) {
			continue
		}
		efforts := []string{}
		if fields[thinking] == "yes" {
			efforts = slices.Clone(piEfforts)
		}
		catalog.Models = append(catalog.Models, Model{ID: id, Name: id, Efforts: efforts})
	}
	if len(catalog.Models) == 0 {
		if line := firstLine(output); line != "" {
			return catalog, fmt.Errorf("the list has no models: %s", line)
		}
		return catalog, errors.New("the list has no models")
	}
	return catalog, nil
}
