package vault

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestResolveDailyPathUsesSingleLocalDate(t *testing.T) {
	cases := []struct {
		name string
		mask string
		now  time.Time
		want string
	}{
		{"default", DefaultDailyMask, time.Date(2027, 1, 3, 0, 30, 0, 0, time.FixedZone("local", 3*3600)),
			"Daily/2027/01/2027-01-03.md"},
		{"repeated tokens", "Journal/YYYY/YYYY-MM/DD/DD-YYYY-MM-DD-YYYYMMDD.md",
			time.Date(2026, 12, 20, 14, 35, 9, 0, time.Local), "Journal/2026/2026-12/20/20-2026-12-20-20261220.md"},
		{"leap day", "Daily/YYYY/MM/YYYY-MM-DD.md", time.Date(2028, 2, 29, 8, 0, 0, 0, time.Local),
			"Daily/2028/02/2028-02-29.md"},
		{"year boundary before", "Daily/YYYY-MM-DD.md", time.Date(2026, 12, 31, 23, 59, 59, 0, time.Local),
			"Daily/2026-12-31.md"},
		{"year boundary after", "Daily/YYYY-MM-DD.md", time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local),
			"Daily/2027-01-01.md"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := ResolveDailyPath(test.mask, test.now)
			if err != nil || got != test.want {
				t.Fatalf("ResolveDailyPath = %q, %v; want %q", got, err, test.want)
			}
		})
	}
}

func TestDocumentationDailyPathExample(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(readme), "\r\n", "\n")
	section := strings.Index(text, "### Daily notes")
	if section < 0 {
		t.Fatal("README is missing the Daily notes section")
	}
	rest := text[section:]
	const documented = "`Daily/2027/01/2027-01-03.md`"
	if !strings.Contains(rest, "on 3 January 2027 local time the default mask selects "+documented) {
		t.Fatal("README daily path example is missing")
	}
	example := strings.Trim(documented, "`")
	got, err := ResolveDailyPath(DefaultDailyMask, time.Date(2027, 1, 3, 0, 30, 0, 0, time.FixedZone("local", 3*3600)))
	if err != nil || got != example {
		t.Fatalf("documented path %q, got %q, %v", example, got, err)
	}
}

func TestResolveDailyPathRejectsInvalidMasks(t *testing.T) {
	invalid := []string{
		"", "C:/YYYY-MM-DD.md", "/Daily/YYYY-MM-DD.md", "../YYYY-MM-DD.md", "Daily/../YYYY-MM-DD.md",
		".git/YYYYMMDD.md", "Daily/YYYY-MM.md", "Daily/YYYY-DD.md", "Daily/MM-DD.md", "Daily/YYYY-MM-DD.txt",
		"Daily/YYYY-MM-DD", "Daily/YYYY-MM-DD.md/", "Daily//YYYY-MM-DD.md", "Daily\\YYYY-MM-DD.md",
		"Daily/YYYY-MM-DD?.md", "Daily/YYYY-MM-DD*.md", "CON/YYYY-MM-DD.md", "Daily/CON.md",
		"Daily/YYYY-MM-DD.", "Daily/YYYY-ММ-DD.md",
	}
	for _, mask := range invalid {
		if err := ValidateDailyMask(mask); !errors.Is(err, ErrDailyMask) {
			t.Fatalf("mask %q accepted: %v", mask, err)
		}
		if _, err := ResolveDailyPath(mask, time.Date(2027, 1, 3, 0, 0, 0, 0, time.Local)); !errors.Is(err, ErrDailyMask) {
			t.Fatalf("resolve mask %q accepted: %v", mask, err)
		}
	}
}
