// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package overlay_test

import (
	"testing"

	"carvel.dev/ytt/pkg/template"
	"carvel.dev/ytt/pkg/yamlmeta"
	"carvel.dev/ytt/pkg/yttlibrary/overlay"
	"github.com/k14s/starlark-go/starlark"
	"github.com/stretchr/testify/require"
)

func matchNothing(_ *starlark.Thread, _ *starlark.Builtin,
	_ starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
	return starlark.False, nil
}

func TestAddExistingKeyWithoutPositions(t *testing.T) {
	matcher := starlark.NewBuiltin("match_nothing", matchNothing)
	newItem := &yamlmeta.MapItem{Key: "a", Value: 1}
	newItem.SetAnnotations(template.NodeAnnotations{
		overlay.AnnotationMatch: template.NodeAnnotation{
			Kwargs: []starlark.Tuple{
				{starlark.String("by"), matcher},
				{starlark.String("missing_ok"), starlark.True},
			},
		},
	})

	_, err := overlay.Op{
		Left: &yamlmeta.Map{
			Items: []*yamlmeta.MapItem{{Key: "a", Value: 0}},
		},
		Right:  &yamlmeta.Map{Items: []*yamlmeta.MapItem{newItem}},
		Thread: &starlark.Thread{},
	}.Apply()

	require.EqualError(t, err, "Map item (key 'a') on line ?: "+
		"Expected key to not already exist, but found it on line ?")
}
