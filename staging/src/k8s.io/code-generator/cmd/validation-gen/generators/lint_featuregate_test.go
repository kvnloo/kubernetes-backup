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

func TestLintFeatureGateCombinations(t *testing.T) {
	cases := []struct {
		name      string
		tags      []string
		wantError bool
		wantMsg   string
	}{{
		name: "featureGate with forbidden when disabled",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:optional"},
	}, {
		name: "featureGate with alpha forbidden when disabled",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:alpha=+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:optional"},
	}, {
		name: "featureGate with required when enabled",
		tags: []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:ifEnabled(GateA)=+k8s:required", "+k8s:optional"},
	}, {
		name:      "featureGate without an enforcement rule",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:optional"},
		wantError: true,
		wantMsg:   "+k8s:featureGate=GateA requires +k8s:ifDisabled(GateA)=+k8s:forbidden",
	}, {
		name:      "featureGate on a required field",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:required"},
		wantError: true,
		wantMsg:   "+k8s:featureGate=GateA cannot be combined with +k8s:required",
	}, {
		name:      "featureGate with immutable when disabled",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:immutable", "+k8s:optional"},
		wantError: true,
		wantMsg:   "+k8s:ifDisabled(GateA)=+k8s:immutable never fires with +k8s:featureGate=GateA",
	}, {
		name:      "two gates with one enforcement rule",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:featureGate=GateB", "+k8s:ifDisabled(GateA)=+k8s:forbidden", "+k8s:optional"},
		wantError: true,
		wantMsg:   "+k8s:featureGate=GateB requires +k8s:ifDisabled(GateB)=+k8s:forbidden",
	}, {
		name:      "featureGate with forbidden under two conditions",
		tags:      []string{"+k8s:featureGate=GateA", "+k8s:ifDisabled(GateA)=+k8s:ifDisabled(GateB)=+k8s:forbidden", "+k8s:optional"},
		wantError: true,
		wantMsg:   "+k8s:featureGate=GateA requires",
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
			if tc.wantMsg != "" {
				found := false
				for _, err := range errs {
					if strings.Contains(err.Error(), tc.wantMsg) {
						found = true
					}
				}
				if !found {
					t.Errorf("lint errors = %v, want one containing %q", errs, tc.wantMsg)
				}
			}
		})
	}
}
