package textbook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// fetchTaxonomy reads the official tag tree and keeps only the display order
// needed by the catalogue: stages, and each stage's subjects and editions.
func fetchTaxonomy(ctx context.Context, client *Client, rawURL string) (*Taxonomy, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	data, err := client.getBytes(ctx, rawURL, 32<<20)
	if err != nil {
		return nil, fmt.Errorf("fetch tag tree: %w", err)
	}
	taxonomy, err := parseTaxonomy(data)
	if err != nil {
		return nil, fmt.Errorf("parse tag tree: %w", err)
	}
	return taxonomy, nil
}

func parseTaxonomy(data []byte) (*Taxonomy, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return nil, err
	}
	t := &Taxonomy{StageSubjects: map[string][]string{}, StageEditions: map[string][]string{}}
	seen := map[string]bool{}
	seenSubjects := map[string]map[string]bool{}
	seenEditions := map[string]map[string]bool{}
	addString := func(dst *[]string, key, value string) {
		if seen[key] {
			return
		}
		seen[key] = true
		*dst = append(*dst, value)
	}
	var walk func(any, string)
	walk = func(value any, stage string) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child, stage)
			}
		case map[string]any:
			name, _ := node["tag_name"].(string)
			dimension, _ := node["tag_dimension_id"].(string)
			current := stage
			if name != "" {
				switch dimension {
				case "zxxxd":
					current = name
					addString(&t.Stages, "s:"+name, name)
					if _, ok := t.StageSubjects[name]; !ok {
						t.StageSubjects[name] = []string{}
						seenSubjects[name] = map[string]bool{}
					}
					if _, ok := t.StageEditions[name]; !ok {
						t.StageEditions[name] = []string{}
						seenEditions[name] = map[string]bool{}
					}
				case "zxxxk":
					if current != "" {
						if !seenSubjects[current][name] {
							seenSubjects[current][name] = true
							t.StageSubjects[current] = append(t.StageSubjects[current], name)
						}
					}
				case "zxxbb":
					if current != "" {
						if !seenEditions[current][name] {
							seenEditions[current][name] = true
							t.StageEditions[current] = append(t.StageEditions[current], name)
						}
					}
				}
			}
			for _, key := range []string{"hierarchies", "children"} {
				if children, ok := node[key]; ok {
					walk(children, current)
				}
			}
		}
	}
	walk(root, "")
	if len(t.Stages) == 0 {
		return nil, fmt.Errorf("no 学段 nodes found")
	}
	return t, nil
}
