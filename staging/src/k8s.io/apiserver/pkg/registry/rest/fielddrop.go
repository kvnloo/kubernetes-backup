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

package rest

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"sync"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/operation"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/component-base/featuregate"
)

type versionedObjectCacheKey struct{}

type versionedObjectCacheEntryKey struct {
	scheme *runtime.Scheme
	gv     schema.GroupVersion
	srcPtr uintptr
}

type cachedVersionedObject struct {
	versionedObjectCacheEntryKey
	versioned runtime.Object
}

type cachedResolvedOptions struct {
	versionedObjectCacheEntryKey
	// Checked on lookup because Prepare may change a strategy's options.
	explicit map[string]bool
	options  map[string]bool
}

// versionedObjectCache shares the converted old object and resolved options
// between field dropping and validation within one request.
type versionedObjectCache struct {
	mu      sync.Mutex
	entries []cachedVersionedObject
	options []cachedResolvedOptions
}

func withVersionedObjectCache(ctx context.Context) context.Context {
	if ctx.Value(versionedObjectCacheKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, versionedObjectCacheKey{}, &versionedObjectCache{})
}

func versionedObjectCacheFrom(ctx context.Context) *versionedObjectCache {
	cache, _ := ctx.Value(versionedObjectCacheKey{}).(*versionedObjectCache)
	return cache
}

func cacheEntryKey(scheme *runtime.Scheme, gv schema.GroupVersion, obj runtime.Object) (versionedObjectCacheEntryKey, bool) {
	if obj == nil {
		return versionedObjectCacheEntryKey{}, false
	}
	v := reflect.ValueOf(obj)
	if v.Kind() != reflect.Pointer {
		return versionedObjectCacheEntryKey{}, false
	}
	return versionedObjectCacheEntryKey{scheme: scheme, gv: gv, srcPtr: v.Pointer()}, true
}

func (c *versionedObjectCache) get(scheme *runtime.Scheme, gv schema.GroupVersion, obj runtime.Object) (runtime.Object, bool) {
	key, ok := cacheEntryKey(scheme, gv, obj)
	if !ok {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.entries {
		if entry.versionedObjectCacheEntryKey == key {
			return entry.versioned, true
		}
	}
	return nil, false
}

func (c *versionedObjectCache) set(scheme *runtime.Scheme, gv schema.GroupVersion, obj, versioned runtime.Object) {
	key, ok := cacheEntryKey(scheme, gv, obj)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.entries {
		if c.entries[i].versionedObjectCacheEntryKey == key {
			c.entries[i].versioned = versioned
			return
		}
	}
	c.entries = append(c.entries, cachedVersionedObject{versionedObjectCacheEntryKey: key, versioned: versioned})
}

func (c *versionedObjectCache) getOptions(scheme *runtime.Scheme, gv schema.GroupVersion, obj runtime.Object, explicit map[string]bool) (map[string]bool, bool) {
	key, ok := cacheEntryKey(scheme, gv, obj)
	if !ok {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.options {
		if entry.versionedObjectCacheEntryKey == key && maps.Equal(entry.explicit, explicit) {
			return entry.options, true
		}
	}
	return nil, false
}

func (c *versionedObjectCache) setOptions(scheme *runtime.Scheme, gv schema.GroupVersion, obj runtime.Object, explicit, options map[string]bool) {
	key, ok := cacheEntryKey(scheme, gv, obj)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.options {
		if c.options[i].versionedObjectCacheEntryKey == key {
			c.options[i].explicit = explicit
			c.options[i].options = options
			return
		}
	}
	c.options = append(c.options, cachedResolvedOptions{versionedObjectCacheEntryKey: key, explicit: explicit, options: options})
}

func cachedResolvedOptionsFrom(ctx context.Context, scheme *runtime.Scheme, gv schema.GroupVersion, obj runtime.Object, explicit map[string]bool) (map[string]bool, bool) {
	cache := versionedObjectCacheFrom(ctx)
	if cache == nil {
		return nil, false
	}
	return cache.getOptions(scheme, gv, obj, explicit)
}

func cacheResolvedOptions(ctx context.Context, scheme *runtime.Scheme, gv schema.GroupVersion, obj runtime.Object, explicit, options map[string]bool) {
	if cache := versionedObjectCacheFrom(ctx); cache != nil {
		cache.setOptions(scheme, gv, obj, explicit, options)
	}
}

func convertToVersionCached(ctx context.Context, scheme *runtime.Scheme, obj runtime.Object, gv schema.GroupVersion) (runtime.Object, error) {
	if cache := versionedObjectCacheFrom(ctx); cache != nil {
		if cached, ok := cache.get(scheme, gv, obj); ok {
			return cached, nil
		}
		versioned, err := scheme.UnsafeConvertToVersion(obj, gv)
		if err != nil {
			return nil, err
		}
		cache.set(scheme, gv, obj, versioned)
		return versioned, nil
	}
	return scheme.UnsafeConvertToVersion(obj, gv)
}

// DeclarativeDropFieldsStrategy defines how a strategy may opt-in to declarative field dropping.
// BeforeCreate and BeforeUpdate run it before PrepareForCreate/PrepareForUpdate
// and before validation.
type DeclarativeDropFieldsStrategy interface {
	// DropFieldsDeclaratively clears fields whose drop rules match the resolved
	// options. Callers must fail the request if it returns an error.
	DropFieldsDeclaratively(ctx context.Context, obj, oldObj runtime.Object, opType operation.Type, config DeclarativeValidationConfig) error
}

// DeclarativeFieldDropper is an implementation of DeclarativeDropFieldsStrategy that
// provides a convenient way for a strategy to opt-in to declarative field dropping.
//
// For example:
//
//		type podStrategy struct {
//		  rest.DeclarativeFieldDropper
//		  names.NameGenerator
//		}
//	    var Strategy = podStrategy{rest.DeclarativeFieldDropper{Scheme: legacyscheme.Scheme}, names.SimpleNameGenerator}
//
// Once a strategy opts-in this way, any generated declarative field dropping code is run automatically.
type DeclarativeFieldDropper struct {
	*runtime.Scheme
	// FeatureGate resolves +k8s:dropField options not set explicitly.
	// Defaults to utilfeature.DefaultFeatureGate when nil.
	FeatureGate featuregate.FeatureGate
}

func (d DeclarativeFieldDropper) DropFieldsDeclaratively(ctx context.Context, obj, oldObj runtime.Object, opType operation.Type, config DeclarativeValidationConfig) error {
	if d.Scheme == nil {
		return nil
	}
	gv, subresources, err := requestInfo(ctx, config.SubresourceGVKMapper)
	if err != nil {
		return fmt.Errorf("declarative field dropping: %w", err)
	}
	gvks, _, err := d.Scheme.ObjectKinds(obj)
	if err != nil {
		return fmt.Errorf("declarative field dropping: %w", err)
	}
	if len(gvks) == 0 {
		return fmt.Errorf("declarative field dropping: no kind registered for %T", obj)
	}
	gvk := gv.WithKind(gvks[0].Kind)
	// Skip the conversion round-trip when nothing is registered for this version.
	if !d.Scheme.HasDropFields(gvk) {
		return nil
	}
	// Don't cache obj because Prepare may mutate it before validation.
	versionedObj, err := d.Scheme.UnsafeConvertToVersion(obj, gv)
	if err != nil {
		return fmt.Errorf("declarative field dropping: converting %T to %s: %w", obj, gvk, err)
	}
	var versionedOldObj runtime.Object
	if oldObj != nil {
		versionedOldObj, err = convertToVersionCached(ctx, d.Scheme, oldObj, gv)
		if err != nil {
			return fmt.Errorf("declarative field dropping: converting old %T to %s: %w", oldObj, gvk, err)
		}
	}
	options, err := ResolveFeatureGateOptions(d.Scheme, featureGateOrDefault(d.FeatureGate), versionedObj, versionedOldObj, subresources, config.Options)
	if err != nil {
		return fmt.Errorf("declarative field dropping: %w", err)
	}
	cacheResolvedOptions(ctx, d.Scheme, gv, obj, config.Options, options)
	op := operation.Operation{Type: opType, Request: operation.Request{Subresources: subresources}, Options: options}
	if !d.Scheme.DropFields(op, versionedObj) {
		return nil
	}
	// Avoid self-conversion when UnsafeConvertToVersion returned obj directly.
	if versionedObj == obj {
		return nil
	}
	if err := d.Scheme.Convert(versionedObj, obj, nil); err != nil {
		return fmt.Errorf("declarative field dropping: converting %s back to %T: %w", gvk, obj, err)
	}
	// Re-convert to verify the reverse conversion actually cleared dropped fields.
	// Hand-written conversions sometimes skip zero values.
	check, err := d.Scheme.ConvertToVersion(obj, gv)
	if err != nil {
		return fmt.Errorf("declarative field dropping: re-converting %T to %s after drop: %w", obj, gvk, err)
	}
	check.GetObjectKind().SetGroupVersionKind(versionedObj.GetObjectKind().GroupVersionKind())
	if !apiequality.Semantic.DeepEqual(check, versionedObj) {
		return fmt.Errorf("declarative field dropping: the reverse conversion from %s to %T did not apply the dropped fields; reverse conversions must overwrite every field", gvk, obj)
	}
	return nil
}
