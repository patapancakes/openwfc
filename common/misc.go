package common

import (
	"errors"
	"reflect"
)

var (
	ErrFrontendBadIndex = errors.New("incorrect connection index")
	ErrBackendBusy      = errors.New("backend is busy")
)

// MaybeUnused is a helper function to mark variables as used to avoid compiler warnings.
func MaybeUnused(v ...any) struct{} {
	return struct{}{}
}

// ShouldNotError panics if the error is not nil.
func ShouldNotError(err error) {
	if err != nil {
		panic(err)
	}
}

// ReverseMap takes a map and returns a new map with the keys and values reversed.
func ReverseMap(m any) any {
	inputType := reflect.TypeOf(m)
	inputValue := reflect.ValueOf(m)
	result := reflect.MakeMap(reflect.MapOf(inputType.Elem(), inputType.Key()))
	for _, key := range inputValue.MapKeys() {
		result.SetMapIndex(inputValue.MapIndex(key), key)
	}
	return result.Interface()
}
