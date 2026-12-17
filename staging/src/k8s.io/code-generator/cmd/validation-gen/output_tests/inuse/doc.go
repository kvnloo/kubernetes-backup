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

package inuse

import (
	"k8s.io/code-generator/cmd/validation-gen/output_tests/tags/featuregate"
	"k8s.io/code-generator/cmd/validation-gen/testscheme"
)

var localSchemeBuilder = testscheme.New()

// Root exercises in-use detection across spec, status, nested structs, slices,
// maps, aliases, opaque fields, and shared multi-leaf gates.
type Root struct {
	TypeMeta int
	Spec     RootSpec
	Status   RootStatus
}

// +k8s:supportsSubresource="/status"
type RootWithStatusSubresource struct {
	TypeMeta int
	Spec     RootSpec
	Status   RootStatus
}

// RootStatus exercises status-scope in-use detection.
type RootStatus struct {
	// +k8s:featureGate=StatusGate
	// +k8s:ifDisabled(StatusGate)=+k8s:forbidden
	// +k8s:optional
	Allocation *Allocation `json:"allocation,omitempty"`

	// Shares SharedGate with Spec.SharedEnabled to test cross-subresource in-use.
	// +k8s:featureGate=SharedGate
	// +k8s:ifDisabled(SharedGate)=+k8s:forbidden
	// +k8s:optional
	SharedState *string `json:"sharedState,omitempty"`
}

// Allocation is a status sub-object.
type Allocation struct {
	Device string `json:"device"`
}

// RootSpec exercises direct leaves and transitive recursion.
type RootSpec struct {
	// +k8s:featureGate=PointerGate
	// +k8s:ifDisabled(PointerGate)=+k8s:forbidden
	// +k8s:optional
	Priority *bool `json:"priority,omitempty"`

	// +k8s:featureGate=BoolGate
	// +k8s:ifDisabled(BoolGate)=+k8s:forbidden
	// +k8s:optional
	Enabled bool `json:"enabled,omitempty"`

	// +k8s:featureGate=IntGate
	// +k8s:ifDisabled(IntGate)=+k8s:forbidden
	// +k8s:optional
	Count int32 `json:"count,omitempty"`

	// +k8s:featureGate=StringGate
	// +k8s:ifDisabled(StringGate)=+k8s:forbidden
	// +k8s:optional
	Mode string `json:"mode,omitempty"`

	// +k8s:featureGate=SharedGate
	// +k8s:ifDisabled(SharedGate)=+k8s:forbidden
	// +k8s:optional
	SharedEnabled *bool `json:"sharedEnabled,omitempty"`

	// Gated pointer to a struct that itself contains a gated field.
	// +k8s:featureGate=OuterGate
	// +k8s:ifDisabled(OuterGate)=+k8s:forbidden
	// +k8s:optional
	Nested *Nested `json:"nested,omitempty"`

	// +k8s:optional
	// +k8s:listType=atomic
	Requests []Request `json:"requests,omitempty"`

	// +k8s:optional
	// +k8s:listType=atomic
	PtrRequests []*Request `json:"ptrRequests,omitempty"`

	// +k8s:optional
	RequestMap map[string]MapItem `json:"requestMap,omitempty"`

	// +k8s:optional
	RequestPtrMap map[string]*MapItem `json:"requestPtrMap,omitempty"`

	// Alias to a struct containing a gated field.
	// +k8s:optional
	AliasField ExactlyAlias `json:"aliasField,omitempty"`

	// Opaque field must not be traversed for in-use detection.
	// +k8s:opaqueType
	// +k8s:optional
	Opaque *Nested `json:"opaque,omitempty"`

	// Opaque list value must not be traversed for in-use detection.
	// +k8s:optional
	// +k8s:listType=atomic
	// +k8s:eachVal=+k8s:opaqueType
	OpaqueList []Nested `json:"opaqueList,omitempty"`

	// Cyclic node reference tests cycle-safe gate discovery and runtime walk.
	// +k8s:optional
	Tree *TreeNode `json:"tree,omitempty"`

	// Cross-package struct pointer exercises InUse_<ForeignType> across packages.
	// +k8s:optional
	ForeignStruct *featuregate.Struct `json:"foreignStruct,omitempty"`
}

// Nested has an inner gated field behind InnerGate.
type Nested struct {
	// +k8s:featureGate=InnerGate
	// +k8s:ifDisabled(InnerGate)=+k8s:forbidden
	// +k8s:optional
	Detail *string `json:"detail,omitempty"`
}

// Request reaches MultiLeafGate directly and through PointerToSub.
type Request struct {
	Name string `json:"name"`

	// +k8s:featureGate=MultiLeafGate
	// +k8s:ifDisabled(MultiLeafGate)=+k8s:forbidden
	// +k8s:optional
	// +k8s:listType=atomic
	Tags []string `json:"tags,omitempty"`

	// +k8s:optional
	Sub *Exactly `json:"sub,omitempty"`
}

// Exactly holds a MultiLeafGate field.
type Exactly struct {
	// +k8s:featureGate=MultiLeafGate
	// +k8s:ifDisabled(MultiLeafGate)=+k8s:forbidden
	// +k8s:optional
	// +k8s:listType=atomic
	Items []string `json:"items,omitempty"`
}

// ExactlyAlias is a defined struct alias over Exactly.
type ExactlyAlias Exactly

// MapItem reaches MapGate inside map values.
type MapItem struct {
	// +k8s:featureGate=MapGate
	// +k8s:ifDisabled(MapGate)=+k8s:forbidden
	// +k8s:optional
	Config *string `json:"config,omitempty"`
}

// TreeNode exercises recursive types in gate discovery and in-use walking.
type TreeNode struct {
	// +k8s:featureGate=TreeGate
	// +k8s:ifDisabled(TreeGate)=+k8s:forbidden
	// +k8s:optional
	Label *string `json:"label,omitempty"`

	// +k8s:optional
	// +k8s:listType=atomic
	Children []*TreeNode `json:"children,omitempty"`
}
