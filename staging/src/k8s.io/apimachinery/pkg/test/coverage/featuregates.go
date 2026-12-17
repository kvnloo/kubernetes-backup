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
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/sets"
)

// FeatureGateState is a state required for a feature gate to count as covered.
type FeatureGateState string

const (
	// FeatureGateEnabled means the gate was on and the value was kept.
	FeatureGateEnabled FeatureGateState = "enabled"
	// FeatureGateDisabled means the gate was off and unused, so the value was dropped or rejected.
	FeatureGateDisabled FeatureGateState = "disabled"
	// FeatureGateInUse means the gate was off, already in use, and kept.
	FeatureGateInUse FeatureGateState = "in-use"
)

var requiredFeatureGateStates = []FeatureGateState{FeatureGateEnabled, FeatureGateDisabled, FeatureGateInUse}

type featureGateKey struct {
	gvk  schema.GroupVersionKind
	gate string
}

var (
	declaredFeatureGates = sets.New[featureGateKey]()
	observedFeatureGates = map[featureGateKey]sets.Set[FeatureGateState]{}
)

// RegisterDeclaredFeatureGates registers the +k8s:featureGate names for gvk.
func RegisterDeclaredFeatureGates(gvk schema.GroupVersionKind, gates []string) {
	rulesMu.Lock()
	defer rulesMu.Unlock()
	for _, gate := range gates {
		declaredFeatureGates.Insert(featureGateKey{gvk: gvk, gate: gate})
	}
}

// RecordObservedFeatureGate marks state as exercised for gate on gvk.
func RecordObservedFeatureGate(gvk schema.GroupVersionKind, gate string, state FeatureGateState) {
	rulesMu.Lock()
	defer rulesMu.Unlock()
	recordFeatureGateLocked(featureGateKey{gvk: gvk, gate: gate}, state)
}

func recordFeatureGateLocked(k featureGateKey, state FeatureGateState) {
	s, ok := observedFeatureGates[k]
	if !ok {
		s = sets.New[FeatureGateState]()
		observedFeatureGates[k] = s
	}
	s.Insert(state)
}

// AssertFeatureGateCoverage returns an error if any declared gate is missing
// any of the three states.
func AssertFeatureGateCoverage() error {
	rulesMu.Lock()
	defer rulesMu.Unlock()

	type uncoveredGate struct {
		gate    string
		missing []FeatureGateState
	}
	byGVK := map[schema.GroupVersionKind][]uncoveredGate{}
	count := 0
	for k := range declaredFeatureGates {
		seen := observedFeatureGates[k]
		var missing []FeatureGateState
		for _, state := range requiredFeatureGateStates {
			if !seen.Has(state) {
				missing = append(missing, state)
			}
		}
		if len(missing) > 0 {
			byGVK[k.gvk] = append(byGVK[k.gvk], uncoveredGate{gate: k.gate, missing: missing})
			count++
		}
	}
	if count == 0 {
		return nil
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
		sort.Slice(items, func(i, j int) bool { return items[i].gate < items[j].gate })
		for _, item := range items {
			states := make([]string, len(item.missing))
			for i, m := range item.missing {
				states[i] = string(m)
			}
			fmt.Fprintf(&sb, "  %s missing: %s\n", item.gate, strings.Join(states, ", "))
		}
	}
	return fmt.Errorf("%d uncovered feature gates:\n%s", count, sb.String())
}
