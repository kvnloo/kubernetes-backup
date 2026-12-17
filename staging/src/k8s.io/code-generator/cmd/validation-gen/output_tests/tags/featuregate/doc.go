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

// +k8s:validation-gen=TypesWithField=TypeMeta
// +k8s:validation-gen-scheme-registry=k8s.io/code-generator/cmd/validation-gen/testscheme.Scheme

// This is a test package.
package featuregate

import "k8s.io/code-generator/cmd/validation-gen/testscheme"

var localSchemeBuilder = testscheme.New()

// Struct tests +k8s:featureGate with +k8s:ifDisabled, +k8s:optional, and +k8s:minLength.
type Struct struct {
	TypeMeta int

	// +k8s:featureGate=MyGate
	// +k8s:ifDisabled(MyGate)=+k8s:forbidden
	// +k8s:optional
	// +k8s:minLength=2
	StringPtrField *string `json:"stringPtrField"`
}

// MultiGateStruct tests multiple +k8s:featureGate tags with +k8s:ifDisabled.
type MultiGateStruct struct {
	TypeMeta int

	// +k8s:featureGate=GateA
	// +k8s:featureGate=GateB
	// +k8s:ifDisabled(GateA)=+k8s:forbidden="requires GateA"
	// +k8s:ifDisabled(GateB)=+k8s:forbidden="requires GateB"
	// +k8s:optional
	MultiGatedField *string `json:"multiGatedField"`
}

// TypesStruct tests +k8s:featureGate with +k8s:ifDisabled across field kinds.
type TypesStruct struct {
	TypeMeta int

	// +k8s:featureGate=SliceGate
	// +k8s:ifDisabled(SliceGate)=+k8s:forbidden
	// +k8s:optional
	// +k8s:eachVal=+k8s:minLength=2
	SliceField []string `json:"sliceField"`

	// +k8s:featureGate=MapGate
	// +k8s:ifDisabled(MapGate)=+k8s:forbidden
	// +k8s:optional
	MapField map[string]string `json:"mapField"`

	// +k8s:featureGate=ValueGate
	// +k8s:ifDisabled(ValueGate)=+k8s:forbidden
	// +k8s:optional
	// +k8s:minLength=2
	ValueField string `json:"valueField"`

	// +k8s:featureGate=StructPtrGate
	// +k8s:ifDisabled(StructPtrGate)=+k8s:forbidden
	// +k8s:optional
	StructPtrField *InnerStruct `json:"structPtrField"`
}

// InnerStruct is a simple struct used as a field type.
type InnerStruct struct {
	TypeMeta int

	// +k8s:required
	// +k8s:minLength=2
	Name string `json:"name"`
}
