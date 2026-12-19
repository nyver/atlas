package document

import "testing"

func TestAnchorSlug(t *testing.T) {
	cases := map[string]string{
		"Привет, мир!":         "привет-мир",
		"  Раздел  2  ":        "раздел-2",
		"API_v2 — обзор":       "api_v2-обзор",
		"Пунктуация: (тест) #": "пунктуация-тест-",
	}
	for input, want := range cases {
		if got := Anchor(input); got != want {
			t.Fatalf("Anchor(%q) = %q, want %q", input, got, want)
		}
	}
}
