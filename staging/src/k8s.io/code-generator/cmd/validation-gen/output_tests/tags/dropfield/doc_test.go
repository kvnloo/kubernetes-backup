/*
Copyright 2025 The Kubernetes Authors.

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

package dropfield

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/operation"
)

func Test(t *testing.T) {
	created := &Struct{StringPtrField: new("Pod")}
	if dropped := DropDisabledFields_Struct(operation.Operation{Type: operation.Create, Options: map[string]bool{"MyGate": false}}, created); !dropped {
		t.Fatal("expected DropDisabledFields_Struct to report dropped=true")
	}
	if created.StringPtrField != nil {
		t.Fatalf("expected StringPtrField wiped on create when gate disabled, got %v", *created.StringPtrField)
	}

	if dropped := DropDisabledFields_Struct(operation.Operation{Type: operation.Create, Options: map[string]bool{"MyGate": false}}, &Struct{}); dropped {
		t.Fatal("expected DropDisabledFields_Struct to report dropped=false when already unset")
	}

	updated := &Struct{StringPtrField: new("Changed")}
	inUseOpts := localSchemeBuilder.ResolveOptions(&Struct{}, &Struct{StringPtrField: new("Pod")})
	if dropped := localSchemeBuilder.DropDisabledFields(operation.Operation{Type: operation.Update, Options: inUseOpts}, updated); dropped {
		t.Fatal("expected DropDisabledFields to report dropped=false when in use")
	}
	if updated.StringPtrField == nil || *updated.StringPtrField != "Changed" {
		t.Fatalf("expected StringPtrField preserved on update when in use, got %v", updated.StringPtrField)
	}
}

func TestMultiGate(t *testing.T) {
	obj := &MultiGateStruct{MultiGatedField: new("val")}
	DropDisabledFields_MultiGateStruct(operation.Operation{Type: operation.Create, Options: map[string]bool{"GateA": true, "GateB": false}}, obj)
	if obj.MultiGatedField != nil {
		t.Fatalf("expected MultiGatedField wiped when GateB disabled, got %v", *obj.MultiGatedField)
	}

	kept := &MultiGateStruct{MultiGatedField: new("val")}
	if dropped := DropDisabledFields_MultiGateStruct(operation.Operation{Type: operation.Create, Options: map[string]bool{"GateA": true, "GateB": true}}, kept); dropped {
		t.Fatal("expected dropped=false when both gates enabled")
	}
	if kept.MultiGatedField == nil || *kept.MultiGatedField != "val" {
		t.Fatalf("expected MultiGatedField kept when both gates enabled, got %v", kept.MultiGatedField)
	}
}
