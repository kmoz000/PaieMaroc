package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
)

// formEdit merges a form save into the current record: the fields whose form
// value differs from base (the record as the form loaded it) are the ones the
// user changed; they are written over current (the record as stored now,
// possibly changed meanwhile by another poste) into out. It returns those
// fields (top-level JSON names, never nil), the only ones synchronised as
// changed.
func formEdit(base, edited, current, out any) ([]string, error) {
	baseFields, err := jsonFields(base)
	if err != nil {
		return nil, err
	}
	editedFields, err := jsonFields(edited)
	if err != nil {
		return nil, err
	}
	merged, err := jsonFields(current)
	if err != nil {
		return nil, err
	}
	changed := []string{}
	for field, value := range editedFields {
		if previous, ok := baseFields[field]; ok && sameJSON(previous, value) {
			continue
		}
		merged[field] = value
		changed = append(changed, field)
	}
	// A field emptied in the form (omitted from its JSON) is a change too.
	for field := range baseFields {
		if _, kept := editedFields[field]; !kept {
			delete(merged, field)
			changed = append(changed, field)
		}
	}
	sort.Strings(changed)
	raw, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	return changed, json.Unmarshal(raw, out)
}

func jsonFields(value any) (map[string]json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	return fields, json.Unmarshal(raw, &fields)
}

// sameJSON compares two JSON values ignoring key order and spacing.
func sameJSON(a, b json.RawMessage) bool {
	decode := func(raw json.RawMessage) (any, bool) {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		return value, decoder.Decode(&value) == nil
	}
	left, okLeft := decode(a)
	right, okRight := decode(b)
	return okLeft && okRight && reflect.DeepEqual(left, right)
}
