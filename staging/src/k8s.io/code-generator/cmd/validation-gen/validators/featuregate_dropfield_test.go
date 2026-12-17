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

package validators

import (
	"reflect"
	"strings"
	"testing"

	"k8s.io/gengo/v2/codetags"
	"k8s.io/gengo/v2/types"
)

func mustParseTag(t *testing.T, s string) codetags.Tag {
	t.Helper()
	tag, err := codetags.Parse(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return tag
}

func TestFeatureGateAndDropFieldRejectWrappers(t *testing.T) {
	strPtr := &types.Type{Name: types.Name{Name: "*string"}, Kind: types.Pointer, Elem: types.String}
	iface := &types.Type{Name: types.Name{Package: "p", Name: "I"}, Kind: types.Interface}
	strct := &types.Type{
		Name:    types.Name{Package: "p", Name: "S"},
		Kind:    types.Struct,
		Members: []types.Member{{Name: "Sub", Type: strPtr, Tags: `json:"sub"`}},
	}
	strctPtr := &types.Type{Name: types.Name{Name: "*S"}, Kind: types.Pointer, Elem: strct}
	array := &types.Type{Name: types.Name{Name: "[2]string"}, Kind: types.Array, Elem: types.String, Len: 2}

	fieldCtx := func(typ *types.Type) Context {
		return Context{Scope: ScopeField, Type: typ, Member: &types.Member{Name: "Field", Type: typ}}
	}

	cases := []struct {
		name    string
		ctx     Context
		tags    []string
		wantErr string
	}{{
		name:    "featureGate under ifDisabled",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:ifDisabled(GateA)=+k8s:featureGate=GateB", "k8s:optional"},
		wantErr: "+k8s:featureGate cannot be nested under +k8s:ifDisabled",
	}, {
		name:    "featureGate under alpha",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:alpha=+k8s:featureGate=GateA", "k8s:optional"},
		wantErr: "+k8s:featureGate cannot be nested under +k8s:alpha",
	}, {
		name:    "featureGate under subfield",
		ctx:     fieldCtx(strctPtr),
		tags:    []string{"k8s:subfield(sub)=+k8s:featureGate=GateA", "k8s:optional"},
		wantErr: "+k8s:featureGate cannot be nested under +k8s:subfield",
	}, {
		name:    "featureGate under ifMode",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:ifMode(x)=+k8s:featureGate=GateA", "k8s:optional"},
		wantErr: "+k8s:featureGate cannot be nested under +k8s:ifMode",
	}, {
		name:    "featureGate under alpha and ifDisabled",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:alpha=+k8s:ifDisabled(GateA)=+k8s:featureGate=GateB", "k8s:optional"},
		wantErr: "+k8s:featureGate cannot be nested under +k8s:ifDisabled",
	}, {
		name:    "featureGate on an interface field",
		ctx:     fieldCtx(iface),
		tags:    []string{"k8s:featureGate=GateA", "k8s:optional"},
		wantErr: "+k8s:featureGate is not supported on fields of kind Interface",
	}, {
		name:    "featureGate on an array field",
		ctx:     fieldCtx(array),
		tags:    []string{"k8s:featureGate=GateA", "k8s:optional"},
		wantErr: "+k8s:featureGate is not supported on fields of kind Array",
	}, {
		name:    "featureGate on a non-pointer struct field",
		ctx:     fieldCtx(strct),
		tags:    []string{"k8s:featureGate=GateA", "k8s:optional"},
		wantErr: "non-pointer structs cannot use the \"k8s:featureGate\" tag",
	}, {
		name:    "dropField under subfield",
		ctx:     fieldCtx(strctPtr),
		tags:    []string{"k8s:subfield(sub)=+k8s:ifDisabled(GateA)=+k8s:dropField", "k8s:optional"},
		wantErr: "+k8s:dropField can only be nested directly under +k8s:ifEnabled or +k8s:ifDisabled, not under +k8s:subfield",
	}, {
		name:    "dropField under alpha",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:alpha=+k8s:ifDisabled(GateA)=+k8s:dropField", "k8s:optional"},
		wantErr: "+k8s:dropField can only be nested directly under +k8s:ifEnabled or +k8s:ifDisabled, not under +k8s:alpha",
	}, {
		name:    "dropField under ifMode",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:ifMode(x)=+k8s:ifDisabled(GateA)=+k8s:dropField", "k8s:optional"},
		wantErr: "+k8s:dropField can only be nested directly under +k8s:ifEnabled or +k8s:ifDisabled, not under +k8s:ifMode",
	}, {
		name:    "dropField under ifDisabled and alpha",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:ifDisabled(GateA)=+k8s:alpha=+k8s:dropField", "k8s:optional"},
		wantErr: "+k8s:dropField can only be nested directly under +k8s:ifEnabled or +k8s:ifDisabled, not under +k8s:alpha",
	}, {
		name:    "bare dropField",
		ctx:     fieldCtx(strPtr),
		tags:    []string{"k8s:dropField", "k8s:optional"},
		wantErr: "+k8s:dropField must be used with +k8s:ifDisabled or +k8s:ifEnabled",
	}, {
		name: "featureGate with dropField when disabled",
		ctx:  fieldCtx(strPtr),
		tags: []string{"k8s:featureGate=GateA", "k8s:ifDisabled(GateA)=+k8s:dropField", "k8s:optional"},
	}, {
		name: "dropField under two conditions",
		ctx:  fieldCtx(strPtr),
		tags: []string{"k8s:ifEnabled(GateA)=+k8s:ifDisabled(GateB)=+k8s:dropField", "k8s:optional"},
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var tags []codetags.Tag
			for _, s := range tc.tags {
				tags = append(tags, mustParseTag(t, s))
			}
			vals, err := globalRegistry.ExtractValidations(tc.ctx, tags...)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("ExtractValidations rejected %v: %v", tc.tags, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ExtractValidations accepted %v: gates=%v dropRules=%v", tc.tags, vals.FeatureGates, vals.DropFieldRules)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ExtractValidations error = %q, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestDropFieldConditionChain(t *testing.T) {
	strPtr := &types.Type{Name: types.Name{Name: "*string"}, Kind: types.Pointer, Elem: types.String}
	ctx := Context{Scope: ScopeField, Type: strPtr, Member: &types.Member{Name: "Field", Type: strPtr}}

	vals, err := globalRegistry.ExtractValidations(ctx,
		mustParseTag(t, "k8s:ifEnabled(GateA)=+k8s:ifDisabled(GateB)=+k8s:dropField"),
		mustParseTag(t, "k8s:optional"))
	if err != nil {
		t.Fatalf("ExtractValidations: %v", err)
	}
	want := []DropFieldRule{{Options: []DropOption{{Option: "GateA", Enabled: true}, {Option: "GateB", Enabled: false}}}}
	if !reflect.DeepEqual(vals.DropFieldRules, want) {
		t.Fatalf("DropFieldRules = %+v, want %+v", vals.DropFieldRules, want)
	}
}

func TestValidationsCarryDropFieldRules(t *testing.T) {
	v := Validations{DropFieldRules: []DropFieldRule{{Options: []DropOption{{Option: "GateA"}}}}}
	if v.Empty() {
		t.Fatal("Empty() = true for a Validations holding only a drop rule")
	}

	c := v.Clone()
	c.DropFieldRules[0] = DropFieldRule{}
	c.DropFieldRules = append(c.DropFieldRules, DropFieldRule{})
	if len(v.DropFieldRules) != 1 || len(v.DropFieldRules[0].Options) != 1 {
		t.Fatalf("Clone() shares DropFieldRules with the original: %+v", v.DropFieldRules)
	}
}
