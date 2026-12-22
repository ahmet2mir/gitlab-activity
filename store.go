package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// Store keeps raw API objects on disk as JSON arrays. Writes merge with what
// is already there, so data GitLab has since pruned (events older than three
// years) is never lost once fetched.
type Store struct{ dir string }

func (s Store) path(name string) string { return filepath.Join(s.dir, name) }

func (s Store) Load(name string) ([]Item, error) {
	data, err := os.ReadFile(s.path(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []Item
	return items, decode(data, &items)
}

func (s Store) Write(name string, v any) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path(name) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(name))
}

// Merge adds items to the named file, replacing entries with the same key.
// It returns the merged content and the number of new keys.
func (s Store) Merge(name string, items []Item, key func(Item) string) ([]Item, int, error) {
	existing, err := s.Load(name)
	if err != nil {
		return nil, 0, err
	}
	byKey := make(map[string]Item, len(existing)+len(items))
	for _, it := range existing {
		byKey[key(it)] = it
	}
	added := 0
	for _, it := range items {
		k := key(it)
		if _, ok := byKey[k]; !ok {
			added++
		}
		byKey[k] = it
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	merged := make([]Item, 0, len(keys))
	for _, k := range keys {
		merged = append(merged, byKey[k])
	}
	return merged, added, s.Write(name, merged)
}

// LoadTyped decodes a stored file into typed structs.
func LoadTyped[T any](s Store, name string) ([]T, error) {
	data, err := os.ReadFile(s.path(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []T
	return out, json.Unmarshal(data, &out)
}

func byID(it Item) string { return str(it, "id") }

func byProjectAndID(it Item) string { return str(it, "project_id") + ":" + str(it, "id") }
