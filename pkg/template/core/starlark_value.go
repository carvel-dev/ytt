// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"fmt"

	"carvel.dev/ytt/pkg/orderedmap"
	"github.com/k14s/starlark-go/starlark"
)

type StarlarkValueToGoValueConversion interface {
	AsGoValue() (interface{}, error)
}

var _ StarlarkValueToGoValueConversion = &StarlarkValue{}

type UnconvertableStarlarkValue interface {
	ConversionHint() string
}

type StarlarkValue struct {
	val starlark.Value
	// lists, dicts and structs whose conversion has started but not finished
	inProgress map[starlark.Value]struct{}
}

func NewStarlarkValue(val starlark.Value) StarlarkValue {
	return StarlarkValue{val: val}
}

func (e StarlarkValue) AsGoValue() (interface{}, error) {
	conv := StarlarkValue{val: e.val, inProgress: map[starlark.Value]struct{}{}}
	return conv.asInterface(e.val)
}

func (e StarlarkValue) AsString() (string, error) {
	if typedVal, ok := e.val.(starlark.String); ok {
		return string(typedVal), nil
	}
	return "", fmt.Errorf("expected a string, but was %s", e.val.Type())
}

func (e StarlarkValue) AsBool() (bool, error) {
	if typedVal, ok := e.val.(starlark.Bool); ok {
		return bool(typedVal), nil
	}
	return false, fmt.Errorf("expected starlark.Bool, but was %T", e.val)
}

func (e StarlarkValue) AsInt64() (int64, error) {
	if typedVal, ok := e.val.(starlark.Int); ok {
		i1, ok := typedVal.Int64()
		if ok {
			return i1, nil
		}
		return 0, fmt.Errorf("expected int64 value")
	}
	return 0, fmt.Errorf("expected starlark.Int")
}

// AsFloat64 converts a Starlark number (either int or float) to the corresponding Go double-precision float.
func (e StarlarkValue) AsFloat64() (float64, error) {
	switch e := e.val.(type) {
	case starlark.Int:
		return float64(e.Float()), nil
	case starlark.Float:
		return float64(e), nil
	}
	return 0, fmt.Errorf("expected float value, but was %T", e.val)
}

// unencodableTypeErr reports a value of a type that has no Go equivalent,
// such as a range.
func unencodableTypeErr(typeName string) error {
	return fmt.Errorf("Unable to convert value: %s "+
		"does not encode", typeName)
}

// uninvokedFuncErr reports a function that was named but never called, which
// is almost always a missing pair of parentheses.
func uninvokedFuncErr(typeName, funcName string) error {
	return fmt.Errorf("Unable to convert value: %s does not encode "+
		"(did you mean to call %s()?)", typeName, funcName)
}

// enterContainer records that the conversion of a list, dict or struct has
// started. Reaching one that is already in progress means the value contains
// itself, which is reported instead of recursing until the stack overflows.
func (e StarlarkValue) enterContainer(val starlark.Value) (func(), error) {
	switch val.(type) {
	case *starlark.Dict, *starlark.List, *StarlarkStruct:
	default:
		return func() {}, nil
	}
	if _, found := e.inProgress[val]; found {
		return nil, fmt.Errorf("Unable to convert value: "+
			"%s contains itself", val.Type())
	}
	e.inProgress[val] = struct{}{}
	return func() { delete(e.inProgress, val) }, nil
}

func (e StarlarkValue) asInterface(val starlark.Value) (interface{}, error) {
	leave, err := e.enterContainer(val)
	if err != nil {
		return nil, err
	}
	defer leave()

	if obj, ok := val.(UnconvertableStarlarkValue); ok {
		return nil, fmt.Errorf("Unable to convert value: %s", obj.ConversionHint())
	}
	if obj, ok := val.(StarlarkValueToGoValueConversion); ok {
		return obj.AsGoValue()
	}

	switch typedVal := val.(type) {
	case nil, starlark.NoneType:
		return nil, nil // TODO is it nil or is it None

	case starlark.Bool:
		return bool(typedVal), nil

	case starlark.String:
		return string(typedVal), nil

	case starlark.Int:
		i1, ok := typedVal.Int64()
		if ok {
			return i1, nil
		}
		i2, ok := typedVal.Uint64()
		if ok {
			return i2, nil
		}
		return nil, fmt.Errorf("Unable to convert value: integer %s "+
			"does not fit in 64 bits", typedVal.String())

	case starlark.Float:
		return float64(typedVal), nil

	case *starlark.Dict:
		return e.dictAsInterface(typedVal)

	case *StarlarkStruct:
		return e.structAsInterface(typedVal)

	case *starlark.List:
		return e.itearableAsInterface(typedVal)

	case starlark.Tuple:
		return e.itearableAsInterface(typedVal)

	case *starlark.Set:
		return e.itearableAsInterface(typedVal)

	case *starlark.Builtin:
		return nil, uninvokedFuncErr(typedVal.Type(), typedVal.Name())

	case *starlark.Function:
		return nil, uninvokedFuncErr(typedVal.Type(), typedVal.Name())

	default:
		return nil, unencodableTypeErr(val.Type())
	}
}

func (e StarlarkValue) dictAsInterface(val *starlark.Dict) (interface{}, error) {
	result := orderedmap.NewMap()
	for _, item := range val.Items() {
		if item.Len() != 2 {
			panic("dict item is not KV")
		}
		key, err := e.asInterface(item.Index(0))
		if err != nil {
			return nil, err
		}
		value, err := e.asInterface(item.Index(1))
		if err != nil {
			return nil, err
		}
		result.Set(key, value)
	}
	return result, nil
}

func (e StarlarkValue) structAsInterface(val *StarlarkStruct) (interface{}, error) {
	// TODO accessing privates
	result := orderedmap.NewMap()
	err := val.data.IterateErr(func(k, v interface{}) error {
		value, err := e.asInterface(v.(starlark.Value))
		if err == nil {
			result.Set(k, value)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (e StarlarkValue) itearableAsInterface(iterable starlark.Iterable) (interface{}, error) {
	iter := iterable.Iterate()
	defer iter.Done()

	var result []interface{}
	var x starlark.Value
	for iter.Next(&x) {
		elem, err := e.asInterface(x)
		if err != nil {
			return nil, err
		}
		result = append(result, elem)
	}
	return result, nil
}
