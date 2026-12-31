package models

import "testing"

func TestFormatQuantity(t *testing.T) {
	tests := []struct {
		name     string
		quantity string
		want     string
	}{
		{name: "integer with trailing zero", quantity: "10", want: "10"},
		{name: "decimal with trailing zeros", quantity: "2.5000", want: "2.5"},
		{name: "whole decimal", quantity: "2.000", want: "2"},
		{name: "fraction", quantity: "0.125", want: "0.125"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := formatQuantity(test.quantity); got != test.want {
				t.Errorf("formatQuantity(%q) = %q, want %q", test.quantity, got, test.want)
			}
		})
	}
}
