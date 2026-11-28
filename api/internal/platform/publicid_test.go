package platform

import "testing"

func TestParsePublicID(t *testing.T) {
	valid := "0b9c3b0e-6f0b-4c6f-8a52-3d2f9a1e7c11"
	cases := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{"lowercase", valid, valid, true},
		{"uppercase is normalised", "0B9C3B0E-6F0B-4C6F-8A52-3D2F9A1E7C11", valid, true},
		{"mixed case", "0b9C3b0e-6F0b-4c6f-8a52-3d2f9a1e7c11", valid, true},
		{"empty", "", "", false},
		{"sequential number", "42", "", false},
		{"no dashes", "0b9c3b0e6f0b4c6f8a523d2f9a1e7c11", "", false},
		{"braces", "{" + valid + "}", "", false},
		{"urn prefix", "urn:uuid:" + valid, "", false},
		{"too short", valid[:35], "", false},
		{"too long", valid + "0", "", false},
		{"non hex", "zb9c3b0e-6f0b-4c6f-8a52-3d2f9a1e7c11", "", false},
		{"leading space", " " + valid, "", false},
		{"trailing newline", valid + "\n", "", false},
		{"sql injection", "' OR 1=1 --", "", false},
		{"dashes in the wrong places", "0b9c3b0e6-f0b-4c6f-8a52-3d2f9a1e7c11", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParsePublicID(tc.input)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if ok && got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
