// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package yamltemplate

import (
	"fmt"
	"reflect"

	tplcore "carvel.dev/ytt/pkg/template/core"
	"carvel.dev/ytt/pkg/yamlmeta"
	"github.com/k14s/starlark-go/starlark"
	"github.com/k14s/starlark-go/syntax"
)

const (
	starlarkFragmentType = "yamlfragment"
)

// StarlarkFragment is an adapter for yamlmeta.Node values in Starlark code
type StarlarkFragment struct {
	data interface{}
	// listLike makes arrays and document sets read from this fragment
	// behave like lists (see NewListLikeStarlarkFragment).
	listLike bool
}

var _ starlark.Value = &StarlarkFragment{}
var _ starlark.Comparable = (*StarlarkFragment)(nil)
var _ starlark.Sequence = (*StarlarkFragment)(nil)
var _ starlark.IterableMapping = (*StarlarkFragment)(nil)
var _ starlark.HasSetKey = (*StarlarkFragment)(nil)
var _ starlark.HasSetIndex = (*StarlarkFragment)(nil)
var _ starlark.Sliceable = (*StarlarkFragment)(nil)

var _ tplcore.StarlarkValueToGoValueConversion = &StarlarkFragment{}
var _ tplcore.GoValueToStarlarkValueConversion = &StarlarkFragment{}

// starlarkSequenceFragment is the yamlfragment that templates see for an
// array or document set. It behaves like a list: `in` checks items and
// indexing follows list rules. It is not a starlark.Mapping, because
// Starlark answers `in` on a mapping by key lookup.
type starlarkSequenceFragment struct {
	fragment StarlarkFragment
}

var _ starlark.Value = &starlarkSequenceFragment{}
var _ starlark.Comparable = (*starlarkSequenceFragment)(nil)
var _ starlark.Sequence = (*starlarkSequenceFragment)(nil)
var _ starlark.HasSetIndex = (*starlarkSequenceFragment)(nil)
var _ starlark.Sliceable = (*starlarkSequenceFragment)(nil)
var _ starlark.HasBinary = (*starlarkSequenceFragment)(nil)

var _ tplcore.StarlarkValueToGoValueConversion = &starlarkSequenceFragment{}
var _ tplcore.GoValueToStarlarkValueConversion = &starlarkSequenceFragment{}

// NewStarlarkFragment wraps data in a StarlarkFragment, which treats an array
// or document set as a mapping from index to item.
// NewListLikeStarlarkFragment gives arrays and document sets list behaviour
// instead.
func NewStarlarkFragment(data interface{}) *StarlarkFragment {
	return &StarlarkFragment{data: data}
}

// NewListLikeStarlarkFragment wraps a yamlmeta value as the yamlfragment that
// templates see: arrays and document sets, including ones nested inside
// data, behave like a list. ytt uses it for fragments it hands to templates.
func NewListLikeStarlarkFragment(data any) starlark.Value {
	switch data.(type) {
	case *yamlmeta.Array, *yamlmeta.DocumentSet:
		return &starlarkSequenceFragment{
			StarlarkFragment{data: data, listLike: true},
		}
	default:
		return &StarlarkFragment{data: data, listLike: true}
	}
}

// wrap converts a value read from s, keeping s's list-like setting for
// nested maps, arrays and document sets.
func (s *StarlarkFragment) wrap(val any) starlark.Value {
	if s.listLike {
		return NewListLikeValue(val)
	}
	return NewGoValueWithYAML(val).AsStarlarkValue()
}

func newDictLikeFragment(data any) starlark.Value {
	return NewStarlarkFragment(data)
}

func (s *StarlarkFragment) String() string {
	return fmt.Sprintf("%s(%T)", starlarkFragmentType, s.data)
}
func (s *StarlarkFragment) Type() string         { return starlarkFragmentType }
func (s *StarlarkFragment) Freeze()              {} // TODO
func (s *StarlarkFragment) Truth() starlark.Bool { return starlark.Bool(s.Len() > 0) }
func (s *StarlarkFragment) Hash() (uint32, error) {
	return 0, fmt.Errorf("unhashable type: %s", starlarkFragmentType)
}

func (s *StarlarkFragment) AsGoValue() (interface{}, error) { return s.data, nil }
func (s *StarlarkFragment) AsStarlarkValue() starlark.Value { return s }

func (s *StarlarkFragment) CompareSameType(op syntax.Token, y starlark.Value, depth int) (bool, error) {
	return false, fmt.Errorf("%s.CompareSameType: Not implemented", starlarkFragmentType) // TODO
}

func (s *StarlarkFragment) Get(k starlark.Value) (v starlark.Value, found bool, err error) {
	wantedKey, err := tplcore.NewStarlarkValue(k).AsGoValue()
	if err != nil {
		return starlark.None, false, err
	}

	switch typedData := s.data.(type) {
	case nil:
		// do nothing

	case *yamlmeta.Map:
		for _, item := range typedData.Items {
			if reflect.DeepEqual(item.Key, wantedKey) {
				return s.wrap(item.Value), true, nil
			}
		}

	case *yamlmeta.Array:
		wantedInt, ok := wantedKey.(int64)
		if !ok {
			return starlark.None, false, fmt.Errorf(
				"%s.Get: Expected array index to be an int64, but was %T", starlarkFragmentType, wantedKey)
		}

		for i, item := range typedData.Items {
			if wantedInt == int64(i) {
				return s.wrap(item.Value), true, nil
			}
		}

	case *yamlmeta.DocumentSet:
		wantedInt, ok := wantedKey.(int64)
		if !ok {
			return starlark.None, false, fmt.Errorf(
				"%s.Get: Expected document set index to be an int64, but was %T", wantedKey, starlarkFragmentType)
		}

		for i, item := range typedData.Items {
			if wantedInt == int64(i) {
				return s.wrap(item.Value), true, nil
			}
		}

	default:
		panic(fmt.Sprintf("%s.Get: Expected value to be a map, array or docset, but was %T",
			starlarkFragmentType, s.data))
	}

	return starlark.None, false, nil
}

func (s *StarlarkFragment) SetKey(k, v starlark.Value) error {
	return fmt.Errorf("%s.SetKey: Not implemented", starlarkFragmentType) // TODO
}

func (s *StarlarkFragment) Index(i int) starlark.Value {
	switch typedData := s.data.(type) {
	case *yamlmeta.Array:
		return s.wrap(typedData.Items[i].Value)
	case *yamlmeta.DocumentSet:
		return s.wrap(typedData.Items[i].Value)
	default:
		panic(fmt.Sprintf("%s.Index: Expected value to be an array or docset, "+
			"but was %T", starlarkFragmentType, s.data))
	}
}

func (s *StarlarkFragment) SetIndex(index int, v starlark.Value) error {
	return fmt.Errorf("%s.SetIndex: Not implemented", starlarkFragmentType) // TODO
}

func (s *StarlarkFragment) Len() int {
	switch typedData := s.data.(type) {
	case nil:
		return 0
	case *yamlmeta.Map:
		return len(typedData.Items)
	case *yamlmeta.Array:
		return len(typedData.Items)
	case *yamlmeta.DocumentSet:
		return len(typedData.Items)
	default:
		panic(fmt.Sprintf("%s.Len: Expected value to be a map, array or docset, but was %T", starlarkFragmentType, s.data))
	}
}

// Items seems to be only used for splatting kwargs
func (s *StarlarkFragment) Items() []starlark.Tuple {
	switch typedData := s.data.(type) {
	case nil:
		return []starlark.Tuple{}

	case *yamlmeta.Map:
		var result []starlark.Tuple
		for _, item := range typedData.Items {
			result = append(result, starlark.Tuple{
				s.wrap(item.Key),
				s.wrap(item.Value),
			})
		}
		return result

	default:
		panic(fmt.Sprintf("%s.Items: Expected value to be a map, but was %T", starlarkFragmentType, s.data))
	}
}

func (s *StarlarkFragment) Slice(start, end, step int) starlark.Value {
	panic(fmt.Sprintf("%s.Slice: Not implemented", starlarkFragmentType)) // TODO
}

func (s *StarlarkFragment) Iterate() starlark.Iterator {
	switch typedData := s.data.(type) {
	case nil:
		return StarlarkFragmentNilIterator{}
	case *yamlmeta.Map:
		return &StarlarkFragmentKeysIterator{data: typedData, parent: s}
	case *yamlmeta.Array:
		return &StarlarkFragmentValuesIterator{data: typedData, parent: s}
	case *yamlmeta.DocumentSet:
		return &StarlarkFragmentValuesIterator{data: typedData, parent: s}
	default:
		panic(fmt.Sprintf("%s.Iterate: Expected value to be a map, array or docset, but was %T", starlarkFragmentType, s.data))
	}
}

type StarlarkFragmentNilIterator struct{}

func (s StarlarkFragmentNilIterator) Next(p *starlark.Value) bool { return false }
func (s StarlarkFragmentNilIterator) Done()                       {}

type StarlarkFragmentKeysIterator struct {
	data   *yamlmeta.Map
	idx    int
	parent *StarlarkFragment
}

func (s *StarlarkFragmentKeysIterator) Next(p *starlark.Value) bool {
	if s.idx < len(s.data.Items) {
		var val starlark.Value = s.parent.wrap(s.data.Items[s.idx].Key)
		*p = val
		s.idx++
		return true
	}
	return false
}

func (s *StarlarkFragmentKeysIterator) Done() {}

type StarlarkFragmentValuesIterator struct {
	data   yamlmeta.Node
	idx    int
	parent *StarlarkFragment
}

func (s *StarlarkFragmentValuesIterator) Next(p *starlark.Value) bool {
	if s.idx < len(s.data.GetValues()) {
		var val starlark.Value

		switch typedData := s.data.(type) {
		case *yamlmeta.Array:
			val = s.parent.wrap(typedData.Items[s.idx].Value)
		case *yamlmeta.DocumentSet:
			val = s.parent.wrap(typedData.Items[s.idx].Value)
		default:
			panic(fmt.Sprintf("%s.Next: Expected value to be an array or "+
				"docset, but was %T", starlarkFragmentType, s.data))
		}
		*p = val
		s.idx++
		return true
	}
	return false
}

func (s *StarlarkFragmentValuesIterator) Done() {}

// The sequence fragment shares its implementation with StarlarkFragment,
// except for `in` (see Binary).

func (s *starlarkSequenceFragment) String() string {
	return s.fragment.String()
}

func (s *starlarkSequenceFragment) Type() string { return s.fragment.Type() }
func (s *starlarkSequenceFragment) Freeze()      { s.fragment.Freeze() }

func (s *starlarkSequenceFragment) Truth() starlark.Bool {
	return s.fragment.Truth()
}

func (s *starlarkSequenceFragment) Hash() (uint32, error) {
	return s.fragment.Hash()
}

func (s *starlarkSequenceFragment) AsGoValue() (any, error) {
	return s.fragment.AsGoValue()
}

func (s *starlarkSequenceFragment) AsStarlarkValue() starlark.Value {
	return s
}

func (s *starlarkSequenceFragment) CompareSameType(
	op syntax.Token, y starlark.Value, depth int,
) (bool, error) {
	return s.fragment.CompareSameType(op, y, depth)
}

func (s *starlarkSequenceFragment) Len() int { return s.fragment.Len() }

func (s *starlarkSequenceFragment) Index(i int) starlark.Value {
	return s.fragment.Index(i)
}

func (s *starlarkSequenceFragment) SetIndex(i int, v starlark.Value) error {
	return s.fragment.SetIndex(i, v)
}

func (s *starlarkSequenceFragment) Slice(
	start, end, step int,
) starlark.Value {
	return s.fragment.Slice(start, end, step)
}

func (s *starlarkSequenceFragment) Iterate() starlark.Iterator {
	return s.fragment.Iterate()
}

// Binary answers `x in s` (and `x not in s`) by comparing x with each item,
// as for a list. It leaves every other operator to Starlark.
func (s *starlarkSequenceFragment) Binary(
	op syntax.Token, x starlark.Value, side starlark.Side,
) (starlark.Value, error) {
	if op != syntax.IN || side != starlark.Right {
		return nil, nil
	}

	for i := 0; i < s.Len(); i++ {
		found, err := starlark.Equal(s.Index(i), x)
		if err != nil {
			return nil, err
		}
		if found {
			return starlark.True, nil
		}
	}
	return starlark.False, nil
}
