package api

import "testing"

func TestParseWorkID(t *testing.T) {
	cases := []struct {
		input string
		want  uint32
	}{
		{"RJ012345", 12345},
		{"rj012345", 12345},
		{"RJ1234567", 1234567},
		{"VJ012345", 300012345},
		{"BJ012345", 400012345},
		{"12345", 12345},
		{"https://asmr.one/work/RJ012345", 12345},
	}
	for _, c := range cases {
		got, err := ParseWorkID(c.input)
		if err != nil {
			t.Fatalf("ParseWorkID(%q) error: %v", c.input, err)
		}
		if got != c.want {
			t.Fatalf("ParseWorkID(%q) = %d, want %d", c.input, got, c.want)
		}
	}
}

func TestFormatWorkIDRoundTrip(t *testing.T) {
	for _, id := range []uint32{12345, 1234567, 300012345, 400012345} {
		text := FormatWorkID(id)
		got, err := ParseWorkID(text)
		if err != nil {
			t.Fatalf("ParseWorkID(%q) error: %v", text, err)
		}
		if got != id {
			t.Fatalf("round trip %d -> %s -> %d", id, text, got)
		}
	}
}

func TestParseWorkIDInvalid(t *testing.T) {
	for _, input := range []string{"", "abc", "RJ", "RJabc"} {
		if _, err := ParseWorkID(input); err == nil {
			t.Fatalf("ParseWorkID(%q) expected error", input)
		}
	}
}

func TestIsLocalWorkID(t *testing.T) {
	if !IsLocalWorkID(12345) {
		t.Fatal("small id should be local")
	}
	if IsLocalWorkID(300012345) {
		t.Fatal("VJ id should not be local")
	}
}
