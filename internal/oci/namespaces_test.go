package oci

import (
	"reflect"
	"testing"

	"github.com/oracle/oci-go-sdk/v65/identity"
)

func TestPointerHelpers(t *testing.T) {
	text := "value"
	boolean := true
	if stringValue(nil) != "" || stringValue(&text) != "value" {
		t.Fatal("unexpected string helper result")
	}
	if boolValue(nil) || !boolValue(&boolean) {
		t.Fatal("unexpected bool helper result")
	}
}

func TestEnumValues(t *testing.T) {
	want := []string{"dev", "prod"}
	value := identity.EnumTagDefinitionValidator{Values: want}
	if got := enumValues(value); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	if got := enumValues(&value); !reflect.DeepEqual(got, want) {
		t.Fatalf("pointer got %#v, want %#v", got, want)
	}
	if got := enumValues(nil); got != nil {
		t.Fatalf("unexpected non-enum values: %#v", got)
	}
	got := enumValues(value)
	got[0] = "changed"
	if value.Values[0] != "dev" {
		t.Fatal("enumValues returned an alias instead of a copy")
	}
}
