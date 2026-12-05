package validate

import "testing"

func TestPhone(t *testing.T) {
	tests := []struct {
		input string
		want  string
		ok    bool
	}{
		{"+27 82 123 4567", "+27821234567", true},
		{"+263 (77) 123-4567", "+263771234567", true},
		{"0821234567", "", false},
		{"+123", "", false},
		{"+27abc12345", "", false},
	}
	for _, test := range tests {
		got, ok := Phone(test.input)
		if ok != test.ok || got != test.want {
			t.Fatalf("Phone(%q) = %q, %v; want %q, %v", test.input, got, ok, test.want, test.ok)
		}
	}
}
