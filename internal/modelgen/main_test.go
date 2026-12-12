package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestRejectModelDrift(t *testing.T) {
	type domain struct {
		Name string `json:"name"`
	}
	type missing struct{}
	type extra struct {
		Name  string `json:"name"`
		Count int32  `json:"count"`
	}
	type changed struct {
		Name int32 `json:"name"`
	}
	for _, tt := range []struct {
		wire any
		want string
	}{
		{missing{}, "Name has no match"},
		{extra{}, "Count has no match"},
		{changed{}, "does not match"},
	} {
		t.Run(reflect.TypeOf(tt.wire).Name(), func(t *testing.T) {
			defer func() {
				if got := recover(); got == nil || !strings.Contains(fmt.Sprint(got), tt.want) {
					t.Fatalf("expected %q, got %v", tt.want, got)
				}
			}()
			g := generator{seen: make(map[reflect.Type]reflect.Type)}
			g.convert("To", reflect.TypeFor[domain](), reflect.TypeOf(tt.wire))
		})
	}
}
