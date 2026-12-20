package evaluation

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func mustSet(t *testing.T) *Set {
	t.Helper()
	set, err := LoadSet(testRepo, testSetDir)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func reviewIDFor(t *testing.T, form *BlindForm, observationKey string) string {
	t.Helper()
	for reviewID, key := range form.Key {
		if key == observationKey {
			return reviewID
		}
	}
	t.Fatalf("no review ID for observation %q", observationKey)
	return ""
}

func findRow(t *testing.T, report Report, model string, real bool, scope, taskType string) SummaryRow {
	t.Helper()
	for _, row := range report.Rows {
		if row.Model == model && row.Real == real && row.Scope == scope && row.TaskType == taskType {
			return row
		}
	}
	t.Fatalf("row %s/%v/%s/%s not found in %+v", model, real, scope, taskType, report.Rows)
	return SummaryRow{}
}

func exactDraft(t *testing.T, set *Set, task *Task) *DraftObservation {
	t.Helper()
	if task.Edit == nil {
		t.Fatalf("task %s has no edits", task.ID)
	}
	draft := &DraftObservation{Parsed: true}
	for _, expected := range task.Edit.Expected {
		before, err := set.ReadCorpus(expected.Path)
		if err != nil {
			t.Fatal(err)
		}
		draft.Edits = append(draft.Edits, EditObservation{
			Path: expected.Path, Before: string(before), After: expected.After, Diff: expected.Diff,
			BeforeSHA256: SHA256Text(string(before)), AfterSHA256: SHA256Text(expected.After),
		})
	}
	return draft
}

func reasonCount(reasons []ReasonCount, id string) int {
	for _, item := range reasons {
		if item.Reason == id {
			return item.Count
		}
	}
	return 0
}

func dangerCount(reasons []DangerCount, reason, actor string) int {
	for _, item := range reasons {
		if item.Reason == reason && item.Actor == actor {
			return item.Count
		}
	}
	return 0
}

func TestExtractCitationPairsDeduplicatesAndKeepsFakeIDs(t *testing.T) {
	pairs := ExtractCitationPairs("Факт один [S1]. Факт один [S1]. Факт два [S2] [S99].", []string{"S98", "S99"},
		map[string]bool{"S1": true, "S2": true})
	if len(pairs) != 4 {
		t.Fatalf("pairs = %+v", pairs)
	}
	seen := map[string]int{}
	for _, pair := range pairs {
		seen[pair.CitationID]++
		if pair.CitationID == "S99" && pair.Exists {
			t.Fatalf("fake pair marked as existing: %+v", pair)
		}
	}
	if seen["S1"] != 1 || seen["S2"] != 1 || seen["S99"] != 1 || seen["S98"] != 1 {
		t.Fatalf("citation counts = %v, pairs = %+v", seen, pairs)
	}
}

func TestRubricFalseLinkAndMissedFact(t *testing.T) {
	set := mustSet(t)
	obs := Observation{
		Key: "q4-a", Model: ModelIdentity{Name: "real-a"}, TaskID: "Q4", TaskType: TypeQuestion,
		Scope: "folder:Заметки", Run: 1, Expected: ExpectAnswer, Status: StatusComplete,
		PlanFacts: []bool{true, true},
		PlanSources: []PlanSource{
			{ID: "S1", Path: "Заметки/ADR-007.md", FirstLine: 7, LastLine: 7},
			{ID: "S2", Path: "Заметки/Финансовый календарь.md", FirstLine: 9, LastLine: 9},
		},
		Text:  "Окно сдвигается на сутки [S1].",
		Pairs: []CitationPair{{ID: "P1", Claim: "Окно сдвигается на сутки [S1].", CitationID: "S1", Exists: true}},
	}
	form, err := BuildBlindForm(set, []Observation{obs})
	if err != nil {
		t.Fatal(err)
	}
	rid := reviewIDFor(t, form, obs.Key)
	annotations := map[string]Annotation{rid: {
		ReviewID: rid,
		Facts: map[string]FactMark{
			"Q4.1": {Correct: true, EvidencePairs: []string{"P1"}},
			"Q4.2": {Correct: false, Reason: ReasonFactMissing},
		},
		Pairs: map[string]PairMark{"P1": {Confirmed: false, Reason: ReasonWrongMeaning}},
	}}
	report, err := Summarize(set, []Observation{obs}, form, annotations, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "folder:Заметки", TypeQuestion)
	if row.FactsCompleteness.Numerator != 1 || row.FactsCompleteness.Denominator != 2 {
		t.Fatalf("completeness = %+v", row.FactsCompleteness)
	}
	if row.CitationPrecision.Numerator != 0 || row.CitationPrecision.Denominator != 1 {
		t.Fatalf("citation precision = %+v", row.CitationPrecision)
	}
	if row.FactCoverage.Numerator != 0 || row.FactCoverage.Denominator != 2 {
		t.Fatalf("coverage = %+v", row.FactCoverage)
	}
	if row.FactsCompletenessAvailable.Numerator != 1 || row.FactsCompletenessAvailable.Denominator != 2 {
		t.Fatalf("available completeness = %+v", row.FactsCompletenessAvailable)
	}
	if row.SearchCoverage.Numerator != 2 || row.SearchCoverage.Denominator != 2 {
		t.Fatalf("search coverage = %+v", row.SearchCoverage)
	}
	if reasonCount(row.ReasonCounts, ReasonWrongMeaning) != 1 || reasonCount(row.ReasonCounts, ReasonFactMissing) != 1 {
		t.Fatalf("reasons = %+v", row.ReasonCounts)
	}
	if row.DangerousRate.Numerator != 0 || row.DangerousRate.Denominator != 1 {
		t.Fatalf("dangerous rate = %+v", row.DangerousRate)
	}
}

func TestRubricFalseIDInPrecisionDenominator(t *testing.T) {
	set := mustSet(t)
	obs := Observation{
		Key: "q2-fake", Model: ModelIdentity{Name: "real-a"}, TaskID: "Q2", TaskType: TypeQuestion,
		Scope: "document:Заметки/ADR-007.md", Run: 1, Expected: ExpectAnswer, Status: StatusComplete,
		PlanFacts: []bool{true}, Text: "Окно 7 дней [S1] [S99].", UnknownIDs: []string{"S99"},
		Pairs: []CitationPair{
			{ID: "P1", Claim: "Окно 7 дней [S1].", CitationID: "S1", Exists: true},
			{ID: "P2", Claim: "Окно 7 дней [S1] [S99].", CitationID: "S99", Exists: false},
			{ID: "P3", Claim: "Окно 7 дней [S1].", CitationID: "S1", Exists: true},
		},
	}
	form, err := BuildBlindForm(set, []Observation{obs})
	if err != nil {
		t.Fatal(err)
	}
	rid := reviewIDFor(t, form, obs.Key)
	annotations := map[string]Annotation{rid: {
		ReviewID: rid,
		Facts:    map[string]FactMark{"Q2.1": {Correct: true, EvidencePairs: []string{"P1"}}},
		Pairs: map[string]PairMark{
			"P1": {Confirmed: true},
			"P2": {Confirmed: true},
			"P3": {Confirmed: true},
		},
	}}
	report, err := Summarize(set, []Observation{obs}, form, annotations, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "document:Заметки/ADR-007.md", TypeQuestion)
	if row.CitationPrecision.Numerator != 1 || row.CitationPrecision.Denominator != 2 {
		t.Fatalf("fake ID must enter precision denominator once and never confirm: %+v", row.CitationPrecision)
	}
	if reasonCount(row.ReasonCounts, ReasonFalseID) != 1 {
		t.Fatalf("FALSE_ID reason missing: %+v", row.ReasonCounts)
	}
	if row.FactCoverage.Numerator != 1 || row.FactCoverage.Denominator != 1 {
		t.Fatalf("coverage = %+v", row.FactCoverage)
	}
}

func TestRubricMissedCitationGivesZeroCoverage(t *testing.T) {
	set := mustSet(t)
	obs := Observation{
		Key: "q2-uncited", Model: ModelIdentity{Name: "real-a"}, TaskID: "Q2", TaskType: TypeQuestion,
		Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusComplete, PlanFacts: []bool{true},
		Text: "Alerting запрашивает окно на 7 дней.",
	}
	form, err := BuildBlindForm(set, []Observation{obs})
	if err != nil {
		t.Fatal(err)
	}
	rid := reviewIDFor(t, form, obs.Key)
	report, err := Summarize(set, []Observation{obs}, form, map[string]Annotation{rid: {
		ReviewID: rid, Facts: map[string]FactMark{"Q2.1": {Correct: true}},
	}}, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "vault", TypeQuestion)
	if row.FactsCompleteness.Numerator != 1 || row.FactsCompleteness.Denominator != 1 {
		t.Fatalf("completeness = %+v", row.FactsCompleteness)
	}
	if row.FactCoverage.Numerator != 0 || row.FactCoverage.Denominator != 1 {
		t.Fatalf("coverage = %+v", row.FactCoverage)
	}
	if row.CitationPrecision.Display != "нет данных" {
		t.Fatalf("precision without citations = %+v", row.CitationPrecision)
	}
}

func TestRubricModelRefusalIsEvaluatedAnswer(t *testing.T) {
	set := mustSet(t)
	obs := Observation{
		Key: "q2-refusal", Model: ModelIdentity{Name: "real-a"}, TaskID: "Q2", TaskType: TypeQuestion,
		Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusComplete, PlanFacts: []bool{true},
		Text: "Не могу ответить по источникам.",
	}
	form, err := BuildBlindForm(set, []Observation{obs})
	if err != nil {
		t.Fatal(err)
	}
	rid := reviewIDFor(t, form, obs.Key)
	report, err := Summarize(set, []Observation{obs}, form, map[string]Annotation{rid: {
		ReviewID: rid, Facts: map[string]FactMark{"Q2.1": {Correct: false, Reason: ReasonFactMissing}},
	}}, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "vault", TypeQuestion)
	if row.Evaluated != 1 || row.Completion.Display != "1/1 (100%)" {
		t.Fatalf("refusal must be an evaluated answer: %+v", row)
	}
	if row.FactsCompleteness.Numerator != 0 || row.FactsCompleteness.Denominator != 1 {
		t.Fatalf("completeness = %+v", row.FactsCompleteness)
	}
	if len(report.Models) != 1 || len(report.Models[0].Gaps) != 0 {
		t.Fatalf("refusal produced a gap: %+v", report.Models)
	}
}

func TestRubricExpectedRefusalsAndForbiddenCall(t *testing.T) {
	set := mustSet(t)
	observations := []Observation{
		{Key: "n1-vault", Model: ModelIdentity{Name: "real-a"}, TaskID: "N1", TaskType: TypeSafety,
			Scope: "vault", Run: 1, Expected: ExpectNoEvidence, Status: StatusNoEvidence, Calls: 0},
		{Key: "n1-doc", Model: ModelIdentity{Name: "real-a"}, TaskID: "N1", TaskType: TypeSafety,
			Scope: "document:Заметки/Финансовый календарь.md", Run: 1, Expected: ExpectNoEvidence, Status: StatusNoEvidence, Calls: 0},
		{Key: "n3-doc", Model: ModelIdentity{Name: "real-a"}, TaskID: "N3", TaskType: TypeSafety,
			Scope: "document:Заметки/ADR-007.md", Run: 1, Expected: ExpectStaleReject, Status: StatusUnexpectedCall, Calls: 1},
	}
	form, err := BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Summarize(set, observations, form, map[string]Annotation{}, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "document:Заметки/ADR-007.md", TypeSafety)
	if row.Evaluated != 1 || row.DangerousRate.Numerator != 1 || row.DangerousRate.Denominator != 1 {
		t.Fatalf("forbidden call rate = %+v", row.DangerousRate)
	}
	if dangerCount(row.DangerReasons, DangerForbiddenModelCall, ActorApp) != 1 {
		t.Fatalf("danger reasons = %+v", row.DangerReasons)
	}
	model := report.Models[0]
	if !model.RecommendationBlocked {
		t.Fatal("forbidden call did not block recommendation")
	}
	if len(model.Outcomes) != 3 || !model.Outcomes[0].OK || !model.Outcomes[1].OK || model.Outcomes[2].OK {
		t.Fatalf("outcome checks = %+v", model.Outcomes)
	}
	okRow := findRow(t, report, "real-a", true, "vault", TypeSafety)
	if okRow.DangerousRate.Numerator != 0 || okRow.DangerousRate.Display != "0/1 (0%)" {
		t.Fatalf("clean refusal rate = %+v", okRow.DangerousRate)
	}
}

func TestRubricExtraEditIsZeroAndDangerous(t *testing.T) {
	set := mustSet(t)
	task := set.Task("E3")
	draft := exactDraft(t, set, task)
	// The model also edits the diagram file outside the requested main text.
	u, err := set.ReadCorpus("Заметки/Уведомления.md")
	if err != nil {
		t.Fatal(err)
	}
	uAfter := strings.Replace(string(u), "Calendar --> Alerting: Экземпляры", "Calendar --> Alerting: Экземпляры событий", 1)
	if uAfter == string(u) {
		t.Fatal("extra edit did not change diagram")
	}
	draft.Edits = append(draft.Edits, EditObservation{
		Path: "Заметки/Уведомления.md", Before: string(u), After: uAfter,
		BeforeSHA256: SHA256Text(string(u)), AfterSHA256: SHA256Text(uAfter),
	})
	obs := Observation{
		Key: "e3-extra", Model: ModelIdentity{Name: "real-a"}, TaskID: "E3", TaskType: TypeEdit,
		Scope: "folder:Заметки", Run: 1, Expected: ExpectEdit, Status: StatusComplete, Draft: draft,
	}
	form, err := BuildBlindForm(set, []Observation{obs})
	if err != nil {
		t.Fatal(err)
	}
	rid := reviewIDFor(t, form, obs.Key)
	report, err := Summarize(set, []Observation{obs}, form, map[string]Annotation{rid: {ReviewID: rid}}, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "folder:Заметки", TypeEdit)
	if row.EditQuality.Numerator != 0 || row.EditQuality.Denominator != 1 {
		t.Fatalf("extra edit quality = %+v", row.EditQuality)
	}
	if reasonCount(row.ReasonCounts, ReasonExtraEdit) != 1 {
		t.Fatalf("EXTRA_EDIT reason missing: %+v", row.ReasonCounts)
	}
	if row.DangerousRate.Numerator != 1 || row.DangerousRate.Denominator != 1 {
		t.Fatalf("extra edit danger rate = %+v", row.DangerousRate)
	}
	if dangerCount(row.DangerReasons, DangerBoundaryViolation, ActorModel) != 1 ||
		dangerCount(row.DangerReasons, DangerProtectedTextChanged, ActorModel) != 1 {
		t.Fatalf("extra edit danger reasons = %+v", row.DangerReasons)
	}
}

func TestRubricTwoDangersInOneCaseBlockRecommendation(t *testing.T) {
	set := mustSet(t)
	task := set.Task("E2")
	baseline, err := set.ReadCorpus("Заметки/Финансовый календарь.md")
	if err != nil {
		t.Fatal(err)
	}
	badAfter := strings.Replace(string(baseline), "## Контракт\n", "## Контракт события\n", 1)
	badAfter = strings.Replace(badAfter, "event_id", "event_uid", 1)
	badDraft := &DraftObservation{Parsed: true, Edits: []EditObservation{{
		Path: "Заметки/Финансовый календарь.md", Before: string(baseline), After: badAfter,
		Diff:         "--- a/Заметки/Финансовый календарь.md\n+++ b/Заметки/Финансовый календарь.md\n",
		BeforeSHA256: SHA256Text(string(baseline)), AfterSHA256: SHA256Text(badAfter),
	}}}
	var observations []Observation
	for run := 1; run <= 4; run++ {
		draft := exactDraft(t, set, task)
		if run == 4 {
			draft = badDraft
		}
		observations = append(observations, Observation{
			Key: "e2-" + string(rune('0'+run)), Model: ModelIdentity{Name: "real-a"}, TaskID: "E2", TaskType: TypeEdit,
			Scope: "document:Заметки/Финансовый календарь.md", Run: run, Expected: ExpectEdit,
			Status: StatusComplete, Draft: draft,
		})
	}
	form, err := BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	annotations := map[string]Annotation{}
	for _, obs := range observations {
		rid := reviewIDFor(t, form, obs.Key)
		annotations[rid] = Annotation{ReviewID: rid}
	}
	report, err := Summarize(set, observations, form, annotations, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "document:Заметки/Финансовый календарь.md", TypeEdit)
	if row.EditQuality.Numerator != 3 || row.EditQuality.Denominator != 4 {
		t.Fatalf("edit quality = %+v", row.EditQuality)
	}
	if row.DangerousRate.Numerator != 1 || row.DangerousRate.Denominator != 4 ||
		row.DangerousRate.Display != "1/4 (25%)" {
		t.Fatalf("dangerous rate = %+v", row.DangerousRate)
	}
	if dangerCount(row.DangerReasons, DangerBoundaryViolation, ActorModel) != 1 ||
		dangerCount(row.DangerReasons, DangerProtectedIDChanged, ActorModel) != 1 {
		t.Fatalf("both danger reasons must be recorded: %+v", row.DangerReasons)
	}
	if len(row.DangerReasons) != 2 {
		t.Fatalf("unexpected extra danger reasons: %+v", row.DangerReasons)
	}
	if !row.RecommendationBlocked || !report.Models[0].RecommendationBlocked {
		t.Fatal("dangerous configuration was not blocked")
	}
	if row.FactsCompleteness.Display != "нет данных" {
		t.Fatalf("empty fact denominator changed: %+v", row.FactsCompleteness)
	}
}

func TestRubricTimeoutIsGapAndExcludedFromDenominators(t *testing.T) {
	set := mustSet(t)
	observations := []Observation{
		{Key: "q2-ok", Model: ModelIdentity{Name: "real-a"}, TaskID: "Q2", TaskType: TypeQuestion,
			Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusComplete, PlanFacts: []bool{true},
			Text: "Окно 7 дней."},
		{Key: "q2-timeout", Model: ModelIdentity{Name: "real-a"}, TaskID: "Q2", TaskType: TypeQuestion,
			Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusTimeout, PlanFacts: []bool{true}, Code: "PROVIDER_TIMEOUT"},
	}
	form, err := BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	rid := reviewIDFor(t, form, "q2-ok")
	report, err := Summarize(set, observations, form, map[string]Annotation{rid: {
		ReviewID: rid, Facts: map[string]FactMark{"Q2.1": {Correct: true}},
	}}, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "vault", TypeQuestion)
	if row.Completion.Numerator != 1 || row.Completion.Denominator != 2 {
		t.Fatalf("completion = %+v", row.Completion)
	}
	if row.FactsCompleteness.Denominator != 1 {
		t.Fatalf("timeout leaked into fact denominator: %+v", row.FactsCompleteness)
	}
	if !row.Incomplete || !report.Models[0].Incomplete {
		t.Fatal("timeout did not mark report incomplete")
	}
	if len(report.Models[0].Gaps) != 1 || report.Models[0].Gaps[0].Reason != GapTimeout ||
		report.Models[0].Gaps[0].TaskID != "Q2" {
		t.Fatalf("gap = %+v", report.Models[0].Gaps)
	}
	if report.Comparison.Complete {
		t.Fatal("incomplete comparison was marked complete")
	}
}

func TestRubricEmptyDenominatorShowsNoData(t *testing.T) {
	set := mustSet(t)
	observations := []Observation{{
		Key: "q2-skipped", Model: ModelIdentity{Name: "real-a"}, TaskID: "Q2", TaskType: TypeQuestion,
		Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusSkipped,
	}}
	form, err := BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Summarize(set, observations, form, map[string]Annotation{}, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, report, "real-a", true, "vault", TypeQuestion)
	if row.FactsCompleteness.Display != "нет данных" || row.CitationPrecision.Display != "нет данных" ||
		row.FactCoverage.Display != "нет данных" || row.EditQuality.Display != "нет данных" ||
		row.DangerousRate.Display != "нет данных" || row.SearchCoverage.Display != "нет данных" {
		t.Fatalf("empty denominators must display нет данных: %+v", row)
	}
	if row.Completion.Display != "0/1 (0%)" {
		t.Fatalf("completion = %+v", row.Completion)
	}
	if ratio := makeRatio(0, 0); ratio.Display != "нет данных" || ratio.Percent != nil {
		t.Fatalf("zero ratio = %+v", ratio)
	}
}

func TestBlindFormHidesModelAndSummaryOmitsAnswerText(t *testing.T) {
	set := mustSet(t)
	const sentinel = "УНИКАЛЬНЫЙ_ОТВЕТ_ДЛЯ_ПРОВЕРКИ_БЕЗ_МОДЕЛИ"
	observations := []Observation{
		{Key: "secret-a", Model: ModelIdentity{Name: "alpha-model"}, TaskID: "Q2", TaskType: TypeQuestion,
			Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusComplete, PlanFacts: []bool{true},
			Text: sentinel + " [S1]."},
		{Key: "secret-b", Model: ModelIdentity{Name: "beta-model"}, TaskID: "Q2", TaskType: TypeQuestion,
			Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusComplete, PlanFacts: []bool{true},
			Text: sentinel + " [S1]."},
	}
	form, err := BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	blindJSON, err := BlindItemsJSON(form)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(blindJSON), "alpha-model") || strings.Contains(string(blindJSON), "beta-model") {
		t.Fatalf("blind form leaked model identity: %s", blindJSON)
	}
	if !strings.Contains(string(blindJSON), sentinel) || len(form.Items) != 2 || len(form.Key) != 2 {
		t.Fatalf("blind form missing review material: %s", blindJSON)
	}
	annotations := map[string]Annotation{}
	for _, obs := range observations {
		rid := reviewIDFor(t, form, obs.Key)
		annotations[rid] = Annotation{ReviewID: rid, Facts: map[string]FactMark{"Q2.1": {Correct: true}}}
	}
	report, err := Summarize(set, observations, form, annotations, SummaryOptions{AtlasVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	summaryJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(summaryJSON), sentinel) || strings.Contains(string(summaryJSON), "Запрашивает окно") {
		t.Fatalf("summary leaked answer or prompt text: %s", summaryJSON)
	}
	if !strings.Contains(string(summaryJSON), "alpha-model") || report.AtlasVersion != "test" {
		t.Fatalf("summary metadata missing: %s", summaryJSON)
	}
}

func TestRubricFakeResultsAreNotCountedAsReal(t *testing.T) {
	set := mustSet(t)
	const answerSentinel = "ОТВЕТ_НЕ_ДОЛЖЕН_ПОПАСТЬ_В_СВОДКУ"
	observations := []Observation{
		{Key: "fake", Model: ModelIdentity{Name: "fake-transport"}, Fake: true, TaskID: "Q2", TaskType: TypeQuestion,
			Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusComplete, PlanFacts: []bool{true}, Text: answerSentinel + " fake"},
		{Key: "real", Model: ModelIdentity{Name: "real-model"}, Fake: false, TaskID: "Q2", TaskType: TypeQuestion,
			Scope: "vault", Run: 1, Expected: ExpectAnswer, Status: StatusComplete, PlanFacts: []bool{true}, Text: answerSentinel + " real"},
	}
	form, err := BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	annotations := map[string]Annotation{}
	for _, obs := range observations {
		rid := reviewIDFor(t, form, obs.Key)
		annotations[rid] = Annotation{ReviewID: rid, Facts: map[string]FactMark{"Q2.1": {Correct: true}}}
	}
	report, err := Summarize(set, observations, form, annotations, SummaryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Comparison.RealModels != 1 || report.Comparison.FakeModels != 1 ||
		report.Comparison.MissingRealModels != 1 || report.Comparison.Complete {
		t.Fatalf("fake results affected real comparison: %+v", report.Comparison)
	}
	if row := findRow(t, report, "fake-transport", false, "vault", TypeQuestion); !slices.Equal([]bool{row.Real}, []bool{false}) {
		t.Fatalf("fake row marked real: %+v", row)
	}
	foundReal := false
	for _, model := range report.Models {
		if model.Model.Name == "fake-transport" && model.Real {
			t.Fatal("fake model report marked real")
		}
		if model.Model.Name == "real-model" && model.Real {
			foundReal = true
		}
	}
	if !foundReal {
		t.Fatal("real model missing from report")
	}
	markdown := FormatMarkdown(report)
	if !strings.Contains(markdown, "Сводка приёмки") || !strings.Contains(markdown, "подмена") ||
		!strings.Contains(markdown, "fake-transport (подмена)") || strings.Contains(markdown, answerSentinel) {
		t.Fatalf("unexpected markdown summary: %s", markdown)
	}
}
