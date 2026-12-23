package server

import (
	"encoding/json"
	"log"
	"sort"
	"strings"
)

// ExtraModel is one entry the operator wants visible in the picker even though
// the account tier does not return it.
type ExtraModel struct {
	ID          string
	DisplayName string
	Placeholder string
}

// ParseExtras reads "id|Display Name|MODEL_PLACEHOLDER_M1,id2|Other Name"
// into entries. The optional third field pins the enum the client sends.
func ParseExtras(s string) []ExtraModel {
	var out []ExtraModel
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Split(part, "|")
		id := strings.TrimSpace(fields[0])
		if id == "" {
			continue
		}
		name := id
		placeholder := ""
		if len(fields) > 1 && strings.TrimSpace(fields[1]) != "" {
			name = strings.TrimSpace(fields[1])
		}
		if len(fields) > 2 {
			placeholder = strings.TrimSpace(fields[2])
		}
		out = append(out, ExtraModel{ID: id, DisplayName: name, Placeholder: placeholder})
	}
	return out
}

// rewriteCatalog optionally relabels every model with the upstream that serves
// it and adds extra entries the account tier does not expose. Only display
// names and the extra clones are touched; IDs, enum placeholders and capability
// flags are preserved. Anything unfamiliar is passed through untouched.
func rewriteCatalog(body []byte, resolve func(string) string, template string, extras []ExtraModel) []byte {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(body, &doc); err != nil {
		return body
	}
	rawModels, ok := doc["models"]
	if !ok {
		return body
	}
	var models map[string]map[string]any
	if err := json.Unmarshal(rawModels, &models); err != nil || len(models) == 0 {
		return body
	}

	relabelled := 0
	if template != "" {
		for id, m := range models {
			upstream := resolve(id)
			if upstream == "" || upstream == id {
				continue
			}
			name, _ := m["displayName"].(string)
			if name == "" {
				name = id
			}
			next := strings.TrimSpace(strings.NewReplacer("{name}", name, "{model}", upstream).Replace(template))
			if next == "" || next == name || len(next) > 160 {
				continue
			}
			m["displayName"] = next
			relabelled++
		}
	}

	added := appendExtras(models, extras)
	if relabelled == 0 && len(added) == 0 {
		return body
	}

	encodedModels, err := json.Marshal(models)
	if err != nil {
		return body
	}
	doc["models"] = encodedModels

	if len(added) > 0 {
		doc["agentModelSorts"] = addToPickerGroups(doc["agentModelSorts"], added)
	}

	out, err := json.Marshal(doc)
	if err != nil {
		return body
	}
	log.Printf("[catalog] relabelled %d, added %d", relabelled, len(added))
	return out
}

// appendExtras clones a free, active template entry for every requested model
// that is missing. Template selection is deterministic because Go map order is
// random and paid or quota-limited entries must never leak into the extras.
func appendExtras(models map[string]map[string]any, extras []ExtraModel) []string {
	template := chooseExtraTemplate(models)
	if template == nil {
		return nil
	}

	var added []string
	for _, e := range extras {
		if _, exists := models[e.ID]; exists {
			continue
		}
		clone := make(map[string]any, len(template))
		for k, v := range template {
			clone[k] = v
		}
		clone["displayName"] = e.DisplayName
		clone["recommended"] = true
		if e.Placeholder != "" {
			clone["model"] = e.Placeholder
		}
		delete(clone, "disabled")
		delete(clone, "tagTitle")
		delete(clone, "tagDescription")
		delete(clone, "quotaInfo")
		models[e.ID] = clone
		added = append(added, e.ID)
	}
	return added
}

func chooseExtraTemplate(models map[string]map[string]any) map[string]any {
	ids := make([]string, 0, len(models))
	for id := range models {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	bestID := ""
	bestScore := -1
	for _, id := range ids {
		m := models[id]
		name, _ := m["displayName"].(string)
		tagTitle, _ := m["tagTitle"].(string)
		if strings.TrimSpace(name) == "" || m["disabled"] == true {
			continue
		}
		if _, limited := m["quotaInfo"]; limited {
			continue
		}
		if strings.Contains(strings.ToLower(tagTitle), "paid") {
			continue
		}

		score := 0
		if m["recommended"] == true {
			score += 4
		}
		if m["supportsThinking"] == true {
			score += 2
		}
		if placement, ok := m["model"].(string); ok && strings.HasPrefix(placement, "MODEL_PLACEHOLDER_") {
			score++
		}
		if score > bestScore {
			bestID = id
			bestScore = score
		}
	}
	if bestID != "" {
		return models[bestID]
	}

	// Some accounts report quota info on every model. In that case still pick
	// a deterministic free, active entry and strip quotaInfo from the clone.
	for _, id := range ids {
		m := models[id]
		name, _ := m["displayName"].(string)
		tagTitle, _ := m["tagTitle"].(string)
		if strings.TrimSpace(name) == "" || m["disabled"] == true {
			continue
		}
		if strings.Contains(strings.ToLower(tagTitle), "paid") {
			continue
		}
		return m
	}
	return nil
}

// addToPickerGroups appends the new IDs to the first picker group so they show
// up in the model selector rather than existing only in the catalog map.
func addToPickerGroups(raw json.RawMessage, ids []string) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var sorts []struct {
		DisplayName string            `json:"displayName"`
		Groups      []json.RawMessage `json:"groups"`
	}
	if err := json.Unmarshal(raw, &sorts); err != nil || len(sorts) == 0 || len(sorts[0].Groups) == 0 {
		return raw
	}
	var group map[string]json.RawMessage
	if err := json.Unmarshal(sorts[0].Groups[0], &group); err != nil {
		return raw
	}
	var modelIDs []string
	if existing, ok := group["modelIds"]; ok {
		_ = json.Unmarshal(existing, &modelIDs)
	}
	seen := map[string]bool{}
	for _, id := range modelIDs {
		seen[id] = true
	}
	for _, id := range ids {
		if !seen[id] {
			modelIDs = append(modelIDs, id)
		}
	}
	encoded, err := json.Marshal(modelIDs)
	if err != nil {
		return raw
	}
	group["modelIds"] = encoded
	encodedGroup, err := json.Marshal(group)
	if err != nil {
		return raw
	}
	sorts[0].Groups[0] = encodedGroup
	out, err := json.Marshal(sorts)
	if err != nil {
		return raw
	}
	return out
}
