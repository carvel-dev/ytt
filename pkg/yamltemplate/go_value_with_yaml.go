// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package yamltemplate

import (
	"fmt"

	tplcore "carvel.dev/ytt/pkg/template/core"
	"carvel.dev/ytt/pkg/yamlmeta"
	"github.com/k14s/starlark-go/starlark"
)

// NewGoValueWithYAML converts val, wrapping maps, arrays and document sets
// with NewStarlarkFragment.
func NewGoValueWithYAML(val interface{}) tplcore.GoValue {
	return tplcore.NewGoValueWithOpts(val, dictLikeYAMLOpts)
}

// NewListLikeValue converts val to a Starlark value like NewGoValueWithYAML,
// but wraps maps, arrays and document sets with NewListLikeStarlarkFragment.
// ytt uses it for values it hands to templates, such as overlay matcher
// arguments.
func NewListLikeValue(val any) starlark.Value {
	return tplcore.NewGoValueWithOpts(val, listLikeYAMLOpts).AsStarlarkValue()
}

// The conversion options are built once, so that a conversion does not
// allocate a closure.
var (
	listLikeYAMLOpts = yamlOpts(NewListLikeStarlarkFragment)
	dictLikeYAMLOpts = yamlOpts(newDictLikeFragment)
)

// yamlOpts converts maps, arrays and document sets with wrapFragment.
func yamlOpts(wrapFragment func(any) starlark.Value) tplcore.GoValueOpts {
	convertFunc := func(valToConvert interface{}) (starlark.Value, bool) {
		switch valToConvert.(type) {
		case *yamlmeta.Map, *yamlmeta.Array, *yamlmeta.DocumentSet:
			return wrapFragment(valToConvert), true
		case *yamlmeta.MapItem, *yamlmeta.ArrayItem, *yamlmeta.Document:
			panic(fmt.Sprintf("Unexpected %#v in conversion of fragment", valToConvert))
		default:
			return starlark.None, false
		}
	}
	return tplcore.GoValueOpts{Convert: convertFunc}
}
