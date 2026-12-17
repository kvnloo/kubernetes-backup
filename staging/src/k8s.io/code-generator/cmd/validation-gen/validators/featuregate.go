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
	"fmt"

	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/code-generator/cmd/validation-gen/util"
	"k8s.io/gengo/v2/codetags"
	"k8s.io/gengo/v2/types"
)

const featureGateTagName = "featureGate"

func init() {
	RegisterTagValidator(&featureGateTagValidator{})
}

// featureGateTagValidator handles +k8s:featureGate=<GateName>.
type featureGateTagValidator struct {
	prefix string
}

func (fgtv *featureGateTagValidator) Init(cfg Config) {
	fgtv.prefix = cfg.TagPrefix
}

func (*featureGateTagValidator) TagName() string {
	return featureGateTagName
}

var featureGateTagValidScopes = sets.New(ScopeField)

func (*featureGateTagValidator) ValidScopes() sets.Set[Scope] {
	return featureGateTagValidScopes
}

func (fgtv *featureGateTagValidator) GetValidations(context Context, tag codetags.Tag) (Validations, error) {
	if tag.Value == "" {
		return Validations{}, fmt.Errorf("missing required feature gate name")
	}
	switch nt := util.NativeType(context.Type); nt.Kind {
	case types.Pointer, types.Slice, types.Map, types.Builtin:
	case types.Struct:
		return Validations{}, fmt.Errorf("non-pointer structs cannot use the %q tag", fgtv.prefix+featureGateTagName)
	default:
		return Validations{}, fmt.Errorf("+%s is not supported on fields of kind %s (supported: pointer, slice, map, builtin)", fgtv.prefix+featureGateTagName, nt.Kind)
	}

	return Validations{
		FeatureGates: []string{tag.Value},
	}, nil
}

func (fgtv *featureGateTagValidator) Docs() TagDoc {
	return TagDoc{
		Tag:            fgtv.TagName(),
		StabilityLevel: TagStabilityLevelAlpha,
		Scopes:         sets.List(fgtv.ValidScopes()),
		Description: "Declares that a field is guarded by a feature gate. A gate is in use when any field " +
			"declaring it is set in the stored object; while a gate is in use its option is treated as enabled " +
			"for the whole request, so +k8s:ifDisabled(<gate>) validations do not reject data that was already " +
			"accepted. A field with this tag must also carry +k8s:ifDisabled(<gate>)=+k8s:forbidden or " +
			"+k8s:ifDisabled(<gate>)=+k8s:dropField for the same gate; the linter enforces this. The tag cannot " +
			"be nested in another tag, and the field must be a pointer, slice, map or builtin.",
		Payloads: []TagPayloadDoc{{
			Description: "<gate-name>",
			Docs:        "The name of the feature gate. Multiple +k8s:featureGate tags may be specified on a field.",
		}},
		PayloadsType:     codetags.ValueTypeString,
		PayloadsRequired: true,
	}
}
