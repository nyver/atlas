package document

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type imageParamsFixture struct {
	Read []struct {
		Name    string `json:"name"`
		Source  string `json:"source"`
		Count   int    `json:"count"`
		Index   int    `json:"index"`
		Width   int    `json:"width"`
		Caption string `json:"caption"`
		Target  string `json:"target"`
		Label   string `json:"label"`
		Wiki    bool   `json:"wiki"`
	} `json:"read"`
	Apply []struct {
		Name     string `json:"name"`
		Source   string `json:"source"`
		Index    int    `json:"index"`
		Width    int    `json:"width"`
		Caption  string `json:"caption"`
		Expected string `json:"expected"`
	} `json:"apply"`
}

func loadImageParamsFixture(t *testing.T) imageParamsFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "tests", "fixtures", "image_params_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture imageParamsFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func TestImageParamsSharedExamples(t *testing.T) {
	fixture := loadImageParamsFixture(t)
	for _, test := range fixture.Read {
		t.Run("read/"+test.Name, func(t *testing.T) {
			occurrences := ScanImageOccurrences(test.Source)
			if len(occurrences) != test.Count {
				t.Fatalf("occurrences = %d, want %d: %+v", len(occurrences), test.Count, occurrences)
			}
			if test.Count == 0 {
				return
			}
			occurrence := occurrences[test.Index]
			if occurrence.Width != test.Width || occurrence.Caption != test.Caption ||
				occurrence.TargetRaw != test.Target || occurrence.LabelRaw != test.Label ||
				occurrence.Wiki != test.Wiki {
				t.Fatalf("occurrence = %+v", occurrence)
			}
		})
	}
	for _, test := range fixture.Apply {
		t.Run("apply/"+test.Name, func(t *testing.T) {
			occurrences := ScanImageOccurrences(test.Source)
			if len(occurrences) <= test.Index {
				t.Fatalf("occurrence missing: %+v", occurrences)
			}
			result, err := ApplyImageParams(test.Source, occurrences[test.Index], ImageParams{
				Width: test.Width, Caption: test.Caption,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result != test.Expected {
				t.Fatalf("result = %q, want %q", result, test.Expected)
			}
		})
	}
}

func TestImageParamsRejectStaleMarker(t *testing.T) {
	original := `![План](plan.png)<!--atlas-image {"width":480}-->`
	changed := `![План](plan.png)<!--atlas-image {"width":320}-->`
	occurrences := ScanImageOccurrences(original)
	if len(occurrences) != 1 {
		t.Fatalf("occurrences = %+v", occurrences)
	}
	if _, err := ApplyImageParams(changed, occurrences[0], ImageParams{Width: 600}); err == nil {
		t.Fatal("changed marker was accepted")
	}
}

func TestImageParamsRejectInvalidInput(t *testing.T) {
	for _, width := range []int{-1, MaxImageWidth + 1} {
		if _, err := NormalizeImageParams(ImageParams{Width: width}); err == nil {
			t.Fatalf("width %d accepted", width)
		}
	}
	for _, source := range []string{
		"![План](plan.png)<!--atlas-image {\"width\":0}-->",
		"![План](plan.png)<!--atlas-image {\"width\":0.5}-->",
		"![План](plan.png)<!--atlas-image {\"width\":480,\"extra\":1}-->",
		"![План](plan.png)<!--atlas-image []-->",
	} {
		occurrences := ScanImageOccurrences(source)
		if len(occurrences) != 1 || occurrences[0].Width != 0 || occurrences[0].Caption != "" {
			t.Fatalf("invalid marker absorbed for %q: %+v", source, occurrences)
		}
	}
}
