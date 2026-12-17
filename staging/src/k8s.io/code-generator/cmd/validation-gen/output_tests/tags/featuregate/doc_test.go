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

package featuregate

import (
	"errors"
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/util/validation/field"
)

func Test(t *testing.T) {
	st := localSchemeBuilder.Test(t)

	// Gate enabled + valid field set: valid.
	st.Value(&Struct{
		StringPtrField: new("Pod"),
	}).Opts(map[string]bool{"MyGate": true}).ExpectValid()

	// Gate enabled + short value: inner minLength runs and fails.
	st.Value(&Struct{
		StringPtrField: new("x"),
	}).Opts(map[string]bool{"MyGate": true}).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField(),
		field.ErrorList{
			field.TooShort(field.NewPath("stringPtrField"), "", 2),
		})

	// Gate enabled + field nil: valid (optional).
	st.Value(&Struct{}).Opts(map[string]bool{"MyGate": true}).ExpectValid()

	// Gate disabled + field nil: valid (forbidden passes, optional short-circuits minLength).
	st.Value(&Struct{}).Opts(map[string]bool{"MyGate": false}).ExpectValid()

	// Gate disabled + short field set (create): forbidden error (short-circuits minLength).
	st.Value(&Struct{
		StringPtrField: new("x"),
	}).Opts(map[string]bool{"MyGate": false}).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField(),
		field.ErrorList{
			field.Forbidden(field.NewPath("stringPtrField"), ""),
		})

	// Gate disabled + unchanged field on update: ratcheted by unchanged-field check.
	st.Value(&Struct{
		StringPtrField: new("Pod"),
	}).OldValue(&Struct{
		StringPtrField: new("Pod"),
	}).Opts(map[string]bool{"MyGate": false}).ExpectValid()

	// Gate disabled + changed field on update without in-use option: forbidden error.
	st.Value(&Struct{
		StringPtrField: new("Changed"),
	}).OldValue(&Struct{
		StringPtrField: new("Pod"),
	}).Opts(map[string]bool{"MyGate": false}).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField(),
		field.ErrorList{
			field.Forbidden(field.NewPath("stringPtrField"), ""),
		})
}

func TestMultiGate(t *testing.T) {
	st := localSchemeBuilder.Test(t)

	// Both gates enabled + field set: valid.
	st.Value(&MultiGateStruct{
		MultiGatedField: new("val"),
	}).Opts(map[string]bool{"GateA": true, "GateB": true}).ExpectValid()

	// Both gates enabled + field nil: valid (optional).
	st.Value(&MultiGateStruct{}).Opts(map[string]bool{"GateA": true, "GateB": true}).ExpectValid()

	// Only GateA enabled + field set: forbidden (GateB disabled).
	st.Value(&MultiGateStruct{
		MultiGatedField: new("val"),
	}).Opts(map[string]bool{"GateA": true, "GateB": false}).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField().ByDetailExact(),
		field.ErrorList{
			field.Forbidden(field.NewPath("multiGatedField"), "requires GateB"),
		})

	// Both gates disabled + field nil: valid.
	st.Value(&MultiGateStruct{}).Opts(map[string]bool{"GateA": false, "GateB": false}).ExpectValid()

	// Both gates disabled + field set: forbidden.
	st.Value(&MultiGateStruct{
		MultiGatedField: new("val"),
	}).Opts(map[string]bool{"GateA": false, "GateB": false}).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField().ByDetailExact(),
		field.ErrorList{
			field.Forbidden(field.NewPath("multiGatedField"), "requires GateA"),
			field.Forbidden(field.NewPath("multiGatedField"), "requires GateB"),
		})
}

func TestTypesAndDeferredValidation(t *testing.T) {
	st := localSchemeBuilder.Test(t)
	allFalse := map[string]bool{
		"SliceGate":     false,
		"MapGate":       false,
		"ValueGate":     false,
		"StructPtrGate": false,
	}
	allTrue := map[string]bool{
		"SliceGate":     true,
		"MapGate":       true,
		"ValueGate":     true,
		"StructPtrGate": true,
	}

	// All gates disabled + unset: valid (deferred eachVal on SliceField is skipped).
	st.Value(&TypesStruct{}).Opts(allFalse).ExpectValid()

	// All gates enabled + valid values: valid.
	st.Value(&TypesStruct{
		SliceField:     []string{"ab"},
		MapField:       map[string]string{"k": "v"},
		ValueField:     "ok",
		StructPtrField: &InnerStruct{Name: "foo"},
	}).Opts(allTrue).ExpectValid()

	// All gates enabled + invalid slice element + invalid value + invalid inner struct: field validations run.
	st.Value(&TypesStruct{
		SliceField:     []string{"x"},
		ValueField:     "x",
		StructPtrField: &InnerStruct{Name: "x"},
	}).Opts(allTrue).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField(),
		field.ErrorList{
			field.TooShort(field.NewPath("sliceField").Index(0), "", 2),
			field.TooShort(field.NewPath("valueField"), "", 2),
			field.TooShort(field.NewPath("structPtrField", "name"), "", 2),
		})

	// All gates disabled + fields set: forbidden for each.
	st.Value(&TypesStruct{
		SliceField:     []string{"x"},
		MapField:       map[string]string{"k": "v"},
		ValueField:     "x",
		StructPtrField: &InnerStruct{Name: "x"},
	}).Opts(allFalse).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField(),
		field.ErrorList{
			field.Forbidden(field.NewPath("sliceField"), ""),
			field.Forbidden(field.NewPath("mapField"), ""),
			field.Forbidden(field.NewPath("valueField"), ""),
			field.Forbidden(field.NewPath("structPtrField"), ""),
		})

	// Undefined options: each gated field surfaces an internal error.
	st.Value(&TypesStruct{}).ExpectMatches(
		field.ErrorMatcher{}.ByType().ByField(),
		field.ErrorList{
			field.InternalError(field.NewPath("sliceField"), errors.New("")),
			field.InternalError(field.NewPath("mapField"), errors.New("")),
			field.InternalError(field.NewPath("valueField"), errors.New("")),
			field.InternalError(field.NewPath("structPtrField"), errors.New("")),
		})
}

func TestFeatureGatesInUse(t *testing.T) {
	gates := localSchemeBuilder.FeatureGates(&Struct{})
	if !slices.Equal(gates, []string{"MyGate"}) {
		t.Fatalf("FeatureGates: got %v, want [MyGate]", gates)
	}
	if inUse := localSchemeBuilder.FeatureGatesInUse(nil); len(inUse) != 0 {
		t.Fatalf("nil old: got %v, want empty", inUse)
	}

	inUse := localSchemeBuilder.FeatureGatesInUse(&Struct{StringPtrField: new("Pod")})
	if !slices.Equal(inUse, []string{"MyGate"}) {
		t.Fatalf("set old: got %v, want [MyGate]", inUse)
	}

	// Simulate REST in-use resolution on update when gate is off: changing value succeeds.
	opts := map[string]bool{}
	for _, g := range gates {
		opts[g] = false
	}
	for _, g := range inUse {
		opts[g] = true
	}
	localSchemeBuilder.Test(t).Value(&Struct{
		StringPtrField: new("Changed"),
	}).OldValue(&Struct{
		StringPtrField: new("Pod"),
	}).Opts(opts).ExpectValid()
}
