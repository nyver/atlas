package document

import (
	"strings"
	"testing"
)

func TestBasePropertiesTypedValues(t *testing.T) {
	raw := `---
title: Service
type: microservice
rps: 40000
code: "0042"
enabled: false
tags: [api, java]
Команда проекта: Ядро
empty: ""
nothing: null
day: 2028-02-29
big: 123456789012345678901234567890
negative: -0.25
owner: "[[Команда]]"
---
# Body

[[Ссылка]]
`
	doc := Parse("Note.md", "md", []byte(raw))
	if doc.BaseInvalid || doc.Meta.Invalid {
		t.Fatalf("unexpected header error: %+v", doc)
	}
	if doc.Meta.Title != "Service" || len(doc.Links) != 2 || doc.Links[1].Line != 18 {
		t.Fatalf("existing metadata/links changed: %+v %+v", doc.Meta, doc.Links)
	}
	checks := map[string]PropertyValue{
		"title":           {Kind: PropertyString, Text: "Service"},
		"type":            {Kind: PropertyString, Text: "microservice"},
		"rps":             {Kind: PropertyNumber, Text: "40000"},
		"code":            {Kind: PropertyString, Text: "0042"},
		"enabled":         {Kind: PropertyBoolean, Text: "false"},
		"Команда проекта": {Kind: PropertyString, Text: "Ядро"},
		"empty":           {Kind: PropertyString, Text: ""},
		"nothing":         {Kind: PropertyNull},
		"day":             {Kind: PropertyDate, Text: "2028-02-29"},
		"big":             {Kind: PropertyNumber, Text: "123456789012345678901234567890"},
		"negative":        {Kind: PropertyNumber, Text: "-0.25"},
		"owner":           {Kind: PropertyString, Text: "[[Команда]]"},
	}
	for key, want := range checks {
		got, ok := doc.BaseProperties[key]
		if !ok || got.Kind != want.Kind || got.Text != want.Text || got.Code != want.Code {
			t.Fatalf("property %q: got %+v want %+v", key, got, want)
		}
	}
	tags := doc.BaseProperties["tags"]
	if tags.Kind != PropertyList || len(tags.Items) != 2 || tags.Items[0].Text != "api" || tags.Items[1].Text != "java" {
		t.Fatalf("tags list: %+v", tags)
	}
}

func TestBasePropertiesErrorsAndLimits(t *testing.T) {
	cases := []struct {
		name    string
		header  string
		invalid bool
		key     string
		code    string
	}{
		{"nested object", "owner:\n  name: X\nname: ok", false, "owner", PropertyErrorObject},
		{"nested list", "values: [[1, 2]]", false, "values", PropertyErrorType},
		{"non finite", "rps: .inf", false, "rps", PropertyErrorNumber},
		{"nan", "rps: .nan", false, "rps", PropertyErrorNumber},
		{"unsupported tag", "data: !!binary aGVsbG8=", false, "data", PropertyErrorType},
		{"duplicate key", "type: a\ntype: b", true, "", ""},
		{"invalid syntax", "type: [", true, "", ""},
		{"unterminated header", "---\ntype: a\n", true, "", ""},
		{"custom tag", "type: !custom x", true, "", ""},
		{"alias", "a: &x value\nb: *x", true, "", ""},
		{"merge", "a: &x {b: 1}\nc:\n  <<: *x", true, "", ""},
	}
	for _, test := range cases {
		raw := "---\n" + test.header + "\n---\n# Body\n"
		if test.name == "unterminated header" {
			raw = test.header
		}
		doc := Parse("Note.md", "md", []byte(raw))
		if test.invalid {
			if !doc.BaseInvalid {
				t.Fatalf("%s: expected invalid header, got %+v", test.name, doc.BaseProperties)
			}
			continue
		}
		if doc.BaseInvalid {
			t.Fatalf("%s: unexpected header error", test.name)
		}
		value, ok := doc.BaseProperties[test.key]
		if !ok || value.Kind != PropertyError || value.Code != test.code {
			t.Fatalf("%s: got %+v want error %s", test.name, value, test.code)
		}
	}
	// A syntactically valid but non-calendar date-looking scalar stays a string
	// (Calendar reports it as an invalid value in its "Без даты" list).
	doc := Parse("Note.md", "md", []byte("---\nreview_on: 2027-02-29\n---\n"))
	if value := doc.BaseProperties["review_on"]; value.Kind != PropertyString || value.Text != "2027-02-29" {
		t.Fatalf("invalid date-like scalar: %+v", value)
	}
	// Empty/no front matter is not an error.
	doc = Parse("Note.md", "md", []byte("# No header\n"))
	if doc.BaseInvalid || len(doc.BaseProperties) != 0 {
		t.Fatalf("no header: %+v", doc)
	}
	// Oversized headers are rejected without publishing partial values.
	large := "---\ntitle: " + strings.Repeat("x", 70*1024) + "\n---\n"
	doc = Parse("Note.md", "md", []byte(large))
	if !doc.BaseInvalid {
		t.Fatal("oversized header accepted")
	}
	// Body headings and link lines stay intact for a valid header with lists.
	doc = Parse("Note.md", "md", []byte("---\ntags: [a, b]\n---\n# H\n\n[[X]]\n"))
	if doc.Headings[0].Line != 4 || doc.Links[0].Line != 6 {
		t.Fatalf("coordinates shifted: %+v %+v", doc.Headings, doc.Links)
	}
}
