/*
Copyright The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package coverage

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/api/operation"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/sets"
)

// DropFieldOutcome is a drop-field behavior required for coverage.
type DropFieldOutcome string

const (
	// DropFieldOutcomeDropped means the field was cleared from non-zero to zero.
	DropFieldOutcomeDropped DropFieldOutcome = "dropped"

	// DropFieldOutcomeKeptWhenEnabled means a non-zero field was kept when the rule did not match.
	DropFieldOutcomeKeptWhenEnabled DropFieldOutcome = "kept-when-enabled"
)

var requiredDropFieldOutcomes = []DropFieldOutcome{DropFieldOutcomeDropped, DropFieldOutcomeKeptWhenEnabled}

// DropFieldOption pairs an option name with the boolean state under which
// dropping triggers (false for +k8s:ifDisabled, true for +k8s:ifEnabled).
type DropFieldOption struct {
	Option  string
	Enabled bool
}

// DropFieldRule describes one +k8s:dropField rule declared on a field path.
type DropFieldRule struct {
	// Subresource is the subresource path the field is written through (e.g. "/" or "/status").
	Subresource string
	// Options holds the option conditions under which the field is dropped.
	Options []DropFieldOption
}

// FieldDropRules maps canonical normalized field paths (using "[*]" for slice/map
// elements) to the drop-field rules declared on them.
type FieldDropRules map[string][]DropFieldRule

type dropRuleKey struct {
	gvk         schema.GroupVersionKind
	subresource string
	path        string
	optionsKey  string
}

var (
	declaredDropFields = map[dropRuleKey][]DropFieldOption{}
	observedDropFields = map[dropRuleKey]sets.Set[DropFieldOutcome]{}
)

func formatOptionsKey(opts []DropFieldOption) string {
	parts := make([]string, len(opts))
	for i, o := range opts {
		if o.Enabled {
			parts[i] = o.Option
		} else {
			parts[i] = "!" + o.Option
		}
	}
	return strings.Join(parts, "&&")
}

func normalizeSubresource(sub string) string {
	if sub == "" {
		return "/"
	}
	if !strings.HasPrefix(sub, "/") {
		return "/" + sub
	}
	return sub
}

// RegisterDeclaredDropFields registers the +k8s:dropField rules declared on one
// GVK by validation-gen.
func RegisterDeclaredDropFields(gvk schema.GroupVersionKind, rules FieldDropRules) {
	rulesMu.Lock()
	defer rulesMu.Unlock()
	for path, rs := range rules {
		for _, r := range rs {
			opts := slices.Clone(r.Options)
			k := dropRuleKey{
				gvk:         gvk,
				subresource: normalizeSubresource(r.Subresource),
				path:        path,
				optionsKey:  formatOptionsKey(opts),
			}
			declaredDropFields[k] = opts
		}
	}
}

// RecordObservedDropFieldOutcome directly records an observed outcome for a
// drop-field rule on (gvk, subresource, path, options).
func RecordObservedDropFieldOutcome(gvk schema.GroupVersionKind, subresource, path string, options []DropFieldOption, outcome DropFieldOutcome) {
	rulesMu.Lock()
	defer rulesMu.Unlock()
	k := dropRuleKey{
		gvk:         gvk,
		subresource: normalizeSubresource(subresource),
		path:        normalizeRuntimePath(path),
		optionsKey:  formatOptionsKey(options),
	}
	recordDropOutcomeLocked(k, outcome)
}

func recordDropOutcomeLocked(k dropRuleKey, outcome DropFieldOutcome) {
	s, ok := observedDropFields[k]
	if !ok {
		s = sets.New[DropFieldOutcome]()
		observedDropFields[k] = s
	}
	s.Insert(outcome)
}

// DropFieldObserver tracks pre-drop field presence so Finish can record outcomes.
type DropFieldObserver struct {
	gvk     schema.GroupVersionKind
	options map[string]bool
	entries []observedEntry
}

type observedEntry struct {
	key         dropRuleKey
	options     []DropFieldOption
	beforeCount int
}

// BeginDropFieldObservation snapshots declared drop-field paths on obj before
// DropFields runs, using the resolved options map.
func BeginDropFieldObservation(gvk schema.GroupVersionKind, subresource string, options map[string]bool, opType operation.Type, obj any) *DropFieldObserver {
	sub := normalizeSubresource(subresource)
	rulesMu.Lock()
	var entries []observedEntry
	for k, opts := range declaredDropFields {
		if k.gvk == gvk && k.subresource == sub {
			entries = append(entries, observedEntry{key: k, options: opts})
		}
	}
	rulesMu.Unlock()
	if len(entries) == 0 {
		return nil
	}
	for i := range entries {
		entries[i].beforeCount = countNonZeroAtPath(obj, entries[i].key.path)
	}
	return &DropFieldObserver{gvk: gvk, options: options, entries: entries}
}

// RestrictToChangedPaths limits recording to paths whose presence differs from
// baseline, so a test only earns coverage for the field it sets.
func (o *DropFieldObserver) RestrictToChangedPaths(baseline any) {
	if o == nil {
		return
	}
	kept := o.entries[:0]
	for _, entry := range o.entries {
		if countNonZeroAtPath(baseline, entry.key.path) != entry.beforeCount {
			kept = append(kept, entry)
		}
	}
	o.entries = kept
}

// Finish compares obj to the snapshot and records drop outcomes and the
// corresponding feature gate states.
func (o *DropFieldObserver) Finish(obj any) {
	if o == nil {
		return
	}
	rulesMu.Lock()
	defer rulesMu.Unlock()
	for _, entry := range o.entries {
		if entry.beforeCount == 0 {
			continue
		}
		defined, holds := ruleCondition(o.options, entry.options)
		if !defined {
			continue
		}
		afterCount := countNonZeroAtPath(obj, entry.key.path)
		switch {
		case holds && afterCount == 0:
			recordDropOutcomeLocked(entry.key, DropFieldOutcomeDropped)
			for _, ro := range entry.options {
				recordFeatureGateLocked(featureGateKey{gvk: o.gvk, gate: ro.Option}, featureGateStateFor(ro.Enabled))
			}
		case !holds && afterCount >= entry.beforeCount:
			recordDropOutcomeLocked(entry.key, DropFieldOutcomeKeptWhenEnabled)
			// Only mismatched options explain why the field was kept.
			for _, ro := range entry.options {
				if o.options[ro.Option] != ro.Enabled {
					recordFeatureGateLocked(featureGateKey{gvk: o.gvk, gate: ro.Option}, featureGateStateFor(!ro.Enabled))
				}
			}
		}
	}
}

func featureGateStateFor(enabled bool) FeatureGateState {
	if enabled {
		return FeatureGateEnabled
	}
	return FeatureGateDisabled
}

func ruleCondition(options map[string]bool, rule []DropFieldOption) (defined, holds bool) {
	if len(rule) == 0 {
		return false, false
	}
	holds = true
	for _, ro := range rule {
		val, ok := options[ro.Option]
		if !ok {
			return false, false
		}
		if val != ro.Enabled {
			holds = false
		}
	}
	return true, holds
}

func normalizeRuntimePath(path string) string {
	if path == nilPathString {
		return ""
	}
	return indexKeyRe.ReplaceAllString(path, "[*]")
}

// AssertDropFieldCoverage returns nil if every rule registered via
// RegisterDeclaredDropFields observed all required behavioral outcomes; otherwise
// an error listing each missing outcome grouped by GVK.
func AssertDropFieldCoverage() error {
	rulesMu.Lock()
	defer rulesMu.Unlock()
	if len(declaredDropFields) == 0 {
		return nil
	}

	type uncoveredDrop struct {
		key     dropRuleKey
		missing []DropFieldOutcome
	}
	var uncovered []uncoveredDrop
	for k := range declaredDropFields {
		seen := observedDropFields[k]
		var missing []DropFieldOutcome
		for _, req := range requiredDropFieldOutcomes {
			if !seen.Has(req) {
				missing = append(missing, req)
			}
		}
		if len(missing) > 0 {
			uncovered = append(uncovered, uncoveredDrop{key: k, missing: missing})
		}
	}
	if len(uncovered) == 0 {
		return nil
	}

	byGVK := map[schema.GroupVersionKind][]uncoveredDrop{}
	for _, u := range uncovered {
		byGVK[u.key.gvk] = append(byGVK[u.key.gvk], u)
	}
	gvks := make([]schema.GroupVersionKind, 0, len(byGVK))
	for gvk := range byGVK {
		gvks = append(gvks, gvk)
	}
	sortGVKs(gvks)

	var sb strings.Builder
	for _, gvk := range gvks {
		fmt.Fprintf(&sb, "%s:\n", formatGVK(gvk))
		items := byGVK[gvk]
		sort.Slice(items, func(i, j int) bool {
			if items[i].key.subresource != items[j].key.subresource {
				return items[i].key.subresource < items[j].key.subresource
			}
			if items[i].key.path != items[j].key.path {
				return items[i].key.path < items[j].key.path
			}
			return items[i].key.optionsKey < items[j].key.optionsKey
		})
		for _, item := range items {
			miss := make([]string, len(item.missing))
			for i, m := range item.missing {
				miss[i] = string(m)
			}
			fmt.Fprintf(&sb, "  [%s] %s (%s) missing: %s\n",
				item.key.subresource, item.key.path, item.key.optionsKey, strings.Join(miss, ", "))
		}
	}
	return fmt.Errorf("%d uncovered drop-field rules:\n%s", len(uncovered), sb.String())
}

func sortGVKs(gvks []schema.GroupVersionKind) {
	sort.Slice(gvks, func(i, j int) bool {
		if gvks[i].Group != gvks[j].Group {
			return gvks[i].Group < gvks[j].Group
		}
		if gvks[i].Version != gvks[j].Version {
			return gvks[i].Version < gvks[j].Version
		}
		return gvks[i].Kind < gvks[j].Kind
	})
}

func formatGVK(gvk schema.GroupVersionKind) string {
	gv := gvk.Group + "/" + gvk.Version
	if gvk.Group == "" {
		gv = gvk.Version
	}
	return gv + ", Kind=" + gvk.Kind
}

// countNonZeroAtPath counts how many non-zero instances exist in root at canonical
// field path (e.g. "spec.sharedX", "spec.requests[*].tolerations").
func countNonZeroAtPath(root any, path string) int {
	if root == nil || path == "" {
		return 0
	}
	return countNonZeroRec(reflect.ValueOf(root), splitPath(path))
}

func splitPath(path string) []string {
	var segs []string
	i := 0
	for i < len(path) {
		switch {
		case path[i] == '.':
			i++
		case strings.HasPrefix(path[i:], "[*]"):
			segs = append(segs, "[*]")
			i += 3
		default:
			start := i
			for i < len(path) && path[i] != '.' && path[i] != '[' {
				i++
			}
			segs = append(segs, path[start:i])
		}
	}
	return segs
}

func unwrapValue(v reflect.Value) (reflect.Value, bool) {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}, false
		}
		v = v.Elem()
	}
	return v, v.IsValid()
}

func countNonZeroRec(v reflect.Value, segs []string) int {
	if len(segs) == 0 {
		return leafNonZeroCount(v)
	}
	seg := segs[0]
	rest := segs[1:]
	v, ok := unwrapValue(v)
	if !ok {
		return 0
	}
	if seg == "[*]" {
		total := 0
		switch v.Kind() {
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				total += countNonZeroRec(v.Index(i), rest)
			}
		case reflect.Map:
			iter := v.MapRange()
			for iter.Next() {
				total += countNonZeroRec(iter.Value(), rest)
			}
		}
		return total
	}
	if v.Kind() != reflect.Struct {
		return 0
	}
	fv, ok := findStructField(v, seg)
	if !ok {
		return 0
	}
	return countNonZeroRec(fv, rest)
}

func leafNonZeroCount(v reflect.Value) int {
	if !v.IsValid() {
		return 0
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return 0
		}
		return 1
	case reflect.Slice, reflect.Map:
		if v.Len() == 0 {
			return 0
		}
		return 1
	default:
		if v.IsZero() {
			return 0
		}
		return 1
	}
}

func jsonFieldName(sf reflect.StructField) (name string, ignored, inline bool) {
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return "", true, false
	}
	parts := strings.Split(tag, ",")
	return parts[0], false, slices.Contains(parts[1:], "inline")
}

func findStructField(v reflect.Value, seg string) (reflect.Value, bool) {
	t := v.Type()
	// 1. Exact JSON tag name match.
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		jname, ignored, _ := jsonFieldName(sf)
		if !ignored && jname == seg {
			return v.Field(i), true
		}
	}
	// 2. Fallback to Go field name when JSON name is empty (e.g. untagged root wrapper fields).
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		jname, ignored, inline := jsonFieldName(sf)
		if !ignored && !inline && jname == "" && sf.Name == seg {
			return v.Field(i), true
		}
	}
	// 3. Search promoted fields inside inline/anonymous embedded structs.
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		jname, ignored, inline := jsonFieldName(sf)
		if !ignored && jname == "" && (sf.Anonymous || inline) {
			embedded, ok := unwrapValue(v.Field(i))
			if ok && embedded.Kind() == reflect.Struct {
				if fv, found := findStructField(embedded, seg); found {
					return fv, true
				}
			}
		}
	}
	return reflect.Value{}, false
}
