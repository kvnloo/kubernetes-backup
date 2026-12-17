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

package generators

import (
	"strings"
	"testing"

	"k8s.io/gengo/v2/types"
)

func TestLintFeatureGateAndDropFieldCombinations(t *testing.T) {
	cases := []struct {
		name      string
		tags      []string
		wantError bool
		wantMsgs  []string
	}{{
		name: "featureGate with forbidden when disabled",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:optional"},
	}, {
		name: "featureGate with dropField when disabled",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:dropField", "+k8s:optional"},
	}, {
		name:      "featureGate without an enforcement rule",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:featureGate=GateA requires +k8s:ifDisabled(GateA)=+k8s:forbidden or +k8s:ifDisabled(GateA)=+k8s:dropField on the same field"},
	}, {
		name:      "featureGate on a required field",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:required"},
		wantError: true,
		wantMsgs:  []string{"+k8s:featureGate=GateA cannot be combined with +k8s:required: every create would fail while GateA is disabled"},
	}, {
		name:      "forbidden and dropField for the same gate",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:ifDisabled(GateA)=+k8s:dropField", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:ifDisabled(GateA)=+k8s:forbidden never fires: +k8s:ifDisabled(GateA)=+k8s:dropField clears the field first"},
	}, {
		name:      "featureGate with immutable when disabled",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:immutable", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:ifDisabled(GateA)=+k8s:immutable never fires with +k8s:featureGate=GateA: a stored value puts GateA in use, which enables the option"},
	}, {
		name:      "dropField without featureGate",
		tags:      []string{"+k8s:ifDisabled(GateA)=+k8s:dropField", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:ifDisabled(GateA)=+k8s:dropField requires +k8s:featureGate=GateA on the same field"},
	}, {
		name:      "featureGate with dropField when enabled",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:ifEnabled(GateA)=+k8s:dropField", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:ifEnabled(GateA)=+k8s:dropField contradicts +k8s:featureGate=GateA: the field would be cleared whenever its own gate is enabled"},
	}, {
		name:      "two gates with one enforcement rule",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:featureGate=GateB", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:featureGate=GateB requires +k8s:ifDisabled(GateB)=+k8s:forbidden or +k8s:ifDisabled(GateB)=+k8s:dropField on the same field"},
	}, {
		name: "two gates with two enforcement rules",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:featureGate=GateB", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:ifDisabled(GateB)=+k8s:dropField", "+k8s:optional"},
	}, {
		name: "dropField when enabled without featureGate",
		tags: []string{"+k8s:ifEnabled(GateA)=+k8s:dropField", "+k8s:optional"},
	}, {
		name: "featureGate with alpha forbidden when disabled",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:alpha=+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:optional"},
	}, {
		name:      "featureGate with forbidden under two conditions",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:ifDisabled(GateB)=+k8s:forbidden", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:featureGate=GateA requires"},
	}, {
		name: "featureGate with required when enabled",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:ifEnabled(GateA)=+k8s:required", "+k8s:optional"},
	}, {
		name:      "dropField under two conditions without featureGate",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:ifEnabled(GateA)=+k8s:ifDisabled(GateB)=+k8s:dropField", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:optional"},
		wantError: true,
		wantMsgs:  []string{"+k8s:ifEnabled(GateA)=+k8s:ifDisabled(GateB)=+k8s:dropField requires +k8s:featureGate=GateB on the same field"},
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			typ := testStruct("T", []types.Member{
				testField("Foo", testPtr(testType("string")), tc.tags...),
			})
			l := newLinter(testTagPrefix, lintRules(validator, testTagPrefix)...)
			if err := l.lintType(typ); err != nil {
				t.Fatalf("lintType: %v", err)
			}
			errs := l.lintErrors[typ]
			if got := len(errs) > 0; got != tc.wantError {
				t.Fatalf("lint errors = %v, wantError = %v", errs, tc.wantError)
			}
			for _, want := range tc.wantMsgs {
				found := false
				for _, err := range errs {
					if strings.Contains(err.Error(), want) {
						found = true
					}
				}
				if !found {
					t.Errorf("lint errors = %v, want one containing %q", errs, want)
				}
			}
		})
	}
}
