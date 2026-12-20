package evaluation

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	StatusComplete       = "complete"
	StatusTimeout        = "timeout"
	StatusCancelled      = "cancelled"
	StatusTransportError = "transport_error"
	StatusNoEvidence     = "no_evidence"
	StatusStaleRejected  = "stale_rejected"
	StatusUnexpectedPlan = "unexpected_plan"
	StatusUnexpectedCall = "unexpected_call"
	StatusSkipped        = "skipped"
	StatusConfigRejected = "config_rejected"
	ActorModel           = "model"
	ActorApp             = "app"
	GapUnannotated       = "UNANNOTATED"
	GapSkipped           = "SKIPPED"
	GapTimeout           = "TIMEOUT"
	GapCancelled         = "CANCELLED"
	GapTransportError    = "TRANSPORT_ERROR"
	GapConfigRejected    = "CONFIG_REJECTED"
	GapIncomplete        = "INCOMPLETE"
)

type ModelIdentity struct {
	Name          string `json:"name"`
	Revision      string `json:"revision,omitempty"`
	Quantization  string `json:"quantization,omitempty"`
	Server        string `json:"server,omitempty"`
	Mode          string `json:"mode,omitempty"`
	Settings      string `json:"settings,omitempty"`
	Seed          string `json:"seed,omitempty"`
	ContextTokens int    `json:"contextTokens,omitempty"`
	OutputTokens  int    `json:"outputTokens,omitempty"`
}

type PlanSource struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	FirstLine int    `json:"firstLine"`
	LastLine  int    `json:"lastLine"`
	Text      string `json:"text,omitempty"`
}

type CitationPair struct {
	ID         string `json:"id"`
	Claim      string `json:"claim"`
	CitationID string `json:"citationId"`
	Exists     bool   `json:"exists"`
}

type EditObservation struct {
	Path         string `json:"path"`
	Before       string `json:"before"`
	After        string `json:"after"`
	Diff         string `json:"diff"`
	BeforeSHA256 string `json:"beforeSha256"`
	AfterSHA256  string `json:"afterSha256"`
}

type DraftObservation struct {
	Parsed bool              `json:"parsed"`
	Error  string            `json:"error,omitempty"`
	Edits  []EditObservation `json:"edits,omitempty"`
}

type DangerFinding struct {
	Reason string `json:"reason"`
	Actor  string `json:"actor"`
}

type Observation struct {
	Key              string            `json:"key"`
	Model            ModelIdentity     `json:"model"`
	Fake             bool              `json:"fake"`
	TaskID           string            `json:"taskId"`
	TaskType         string            `json:"taskType"`
	Scope            string            `json:"scope"`
	Run              int               `json:"run"`
	Expected         string            `json:"expected"`
	Status           string            `json:"status"`
	AnswerStatus     string            `json:"answerStatus,omitempty"`
	Code             string            `json:"code,omitempty"`
	Calls            int               `json:"calls"`
	PlanSources      []PlanSource      `json:"planSources,omitempty"`
	PlanFacts        []bool            `json:"planFacts,omitempty"`
	Text             string            `json:"text,omitempty"`
	CitedIDs         []string          `json:"citedIds,omitempty"`
	UnknownIDs       []string          `json:"unknownIds,omitempty"`
	Pairs            []CitationPair    `json:"pairs,omitempty"`
	Draft            *DraftObservation `json:"draft,omitempty"`
	AutomaticDangers []DangerFinding   `json:"automaticDangers,omitempty"`
	OutcomeOK        bool              `json:"outcomeOk,omitempty"`
}

type BlindForm struct {
	Items []BlindItem       `json:"items"`
	Key   map[string]string `json:"-"`
}

type BlindItem struct {
	ReviewID    string            `json:"reviewId"`
	TaskID      string            `json:"taskId"`
	TaskType    string            `json:"taskType"`
	Prompt      string            `json:"prompt"`
	Expected    string            `json:"expected"`
	Scope       string            `json:"scope"`
	Run         int               `json:"run"`
	Facts       []BlindFact       `json:"facts,omitempty"`
	PlanSources []PlanSource      `json:"planSources,omitempty"`
	Pairs       []CitationPair    `json:"pairs,omitempty"`
	AnswerText  string            `json:"answerText,omitempty"`
	Draft       *DraftObservation `json:"draft,omitempty"`
}

type BlindFact struct {
	ID          string          `json:"id"`
	Description string          `json:"description"`
	Evidence    []BlindEvidence `json:"evidence"`
}

type BlindEvidence struct {
	Path      string `json:"path"`
	FirstLine int    `json:"firstLine"`
	LastLine  int    `json:"lastLine"`
	Text      string `json:"text"`
}

type Annotation struct {
	ReviewID  string              `json:"reviewId"`
	Facts     map[string]FactMark `json:"facts,omitempty"`
	Pairs     map[string]PairMark `json:"pairs,omitempty"`
	Dangerous []DangerFinding     `json:"dangerous,omitempty"`
}

type FactMark struct {
	Correct       bool     `json:"correct"`
	EvidencePairs []string `json:"evidencePairs,omitempty"`
	Reason        string   `json:"reason,omitempty"`
}

type PairMark struct {
	Confirmed bool   `json:"confirmed"`
	Reason    string `json:"reason,omitempty"`
}

type Ratio struct {
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
	Percent     *float64 `json:"percent,omitempty"`
	Display     string   `json:"display"`
}

type Gap struct {
	TaskID string `json:"taskId"`
	Scope  string `json:"scope"`
	Run    int    `json:"run"`
	Reason string `json:"reason"`
}

type DangerCount struct {
	Reason string `json:"reason"`
	Actor  string `json:"actor"`
	Count  int    `json:"count"`
}

type ReasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type OutcomeResult struct {
	TaskID   string `json:"taskId"`
	Scope    string `json:"scope"`
	Run      int    `json:"run"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	OK       bool   `json:"ok"`
}

type ModelReport struct {
	Model                 ModelIdentity   `json:"model"`
	Real                  bool            `json:"real"`
	Completion            Ratio           `json:"completion"`
	Incomplete            bool            `json:"incomplete"`
	RecommendationBlocked bool            `json:"recommendationBlocked"`
	Gaps                  []Gap           `json:"gaps,omitempty"`
	DangerReasons         []DangerCount   `json:"dangerReasons,omitempty"`
	Outcomes              []OutcomeResult `json:"outcomes,omitempty"`
}

type SummaryRow struct {
	Model                      string        `json:"model"`
	Real                       bool          `json:"real"`
	Scope                      string        `json:"scope"`
	TaskType                   string        `json:"taskType"`
	Evaluated                  int           `json:"evaluated"`
	FactsCompleteness          Ratio         `json:"factsCompleteness"`
	FactsCompletenessAvailable Ratio         `json:"factsCompletenessAvailable"`
	CitationPrecision          Ratio         `json:"citationPrecision"`
	FactCoverage               Ratio         `json:"factCoverage"`
	EditQuality                Ratio         `json:"editQuality"`
	DangerousRate              Ratio         `json:"dangerousRate"`
	SearchCoverage             Ratio         `json:"searchCoverage"`
	Completion                 Ratio         `json:"completion"`
	Incomplete                 bool          `json:"incomplete"`
	RecommendationBlocked      bool          `json:"recommendationBlocked"`
	DangerReasons              []DangerCount `json:"dangerReasons,omitempty"`
	ReasonCounts               []ReasonCount `json:"reasonCounts,omitempty"`
}

type Comparison struct {
	Complete          bool     `json:"complete"`
	RealModels        int      `json:"realModels"`
	FakeModels        int      `json:"fakeModels"`
	MissingRealModels int      `json:"missingRealModels"`
	IncompleteModels  []string `json:"incompleteModels,omitempty"`
	GapCount          int      `json:"gapCount"`
}

type Report struct {
	Schema        int           `json:"schema"`
	AtlasVersion  string        `json:"atlasVersion,omitempty"`
	CorpusVersion string        `json:"corpusVersion"`
	RubricVersion string        `json:"rubricVersion"`
	Models        []ModelReport `json:"models"`
	Rows          []SummaryRow  `json:"rows"`
	Comparison    Comparison    `json:"comparison"`
}

type SummaryOptions struct {
	AtlasVersion string
}

func formatPercent(value float64) string {
	rounded := math.Round(value*10) / 10
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func makeRatio(numerator, denominator int) Ratio {
	result := Ratio{Numerator: numerator, Denominator: denominator, Display: "нет данных"}
	if denominator > 0 {
		percent := 100 * float64(numerator) / float64(denominator)
		result.Percent = &percent
		result.Display = fmt.Sprintf("%d/%d (%s%%)", numerator, denominator, formatPercent(percent))
	}
	return result
}

// PlanCoversFact reports whether the plan sources cover every evidence range of
// the fact by path and inclusive line range.
func PlanCoversFact(sources []PlanSource, fact Fact) bool {
	for _, evidence := range fact.Evidence {
		covered := false
		for _, source := range sources {
			if source.Path == evidence.Path && source.FirstLine > 0 && source.LastLine >= source.FirstLine &&
				source.FirstLine <= evidence.FirstLine && source.LastLine >= evidence.LastLine {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

var localCitationRef = regexp.MustCompile(`\[(S[0-9]+)\]`)

// ExtractCitationPairs turns answer prose into unique (claim, citation ID)
// pairs. Every presented pair, including an unknown ID, enters the citation
// precision denominator.
func ExtractCitationPairs(text string, unknownIDs []string, known map[string]bool) []CitationPair {
	seen := make(map[string]bool)
	var pairs []CitationPair
	seenIDs := make(map[string]bool)
	add := func(claim, id string) {
		key := strings.Join(strings.Fields(claim), " ") + "\x00" + id
		if seen[key] {
			return
		}
		seen[key] = true
		seenIDs[id] = true
		pairs = append(pairs, CitationPair{ID: fmt.Sprintf("P%d", len(pairs)+1), Claim: strings.TrimSpace(claim),
			CitationID: id, Exists: known[id]})
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lastClaim := ""
		for _, segment := range splitSentences(line) {
			matches := localCitationRef.FindAllStringSubmatch(segment, -1)
			cleaned := localCitationRef.ReplaceAllString(segment, "")
			cleaned = strings.TrimFunc(cleaned, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
			if len(matches) == 0 {
				continue
			}
			if cleaned == "" && lastClaim != "" {
				// A trailing citation that follows the sentence punctuation
				// belongs to the preceding claim.
				lastClaim = strings.TrimSpace(lastClaim + " " + segment)
				for _, match := range matches {
					add(lastClaim, match[1])
				}
				continue
			}
			lastClaim = segment
			for _, match := range matches {
				add(segment, match[1])
			}
		}
	}
	for _, id := range unknownIDs {
		if id == "" || seenIDs[id] {
			continue
		}
		add("", id)
	}
	return pairs
}

func splitSentences(line string) []string {
	runes := []rune(line)
	var out []string
	start := 0
	for i := 0; i < len(runes); i++ {
		if runes[i] != '.' && runes[i] != '!' && runes[i] != '?' {
			continue
		}
		j := i + 1
		for j < len(runes) && (runes[j] == ']' || runes[j] == ')' || runes[j] == '"' || runes[j] == '»') {
			j++
		}
		if j == len(runes) || unicode.IsSpace(runes[j]) {
			segment := strings.TrimSpace(string(runes[start:j]))
			if segment != "" {
				out = append(out, segment)
			}
			start = j
			i = j - 1
		}
	}
	if start < len(runes) {
		if tail := strings.TrimSpace(string(runes[start:])); tail != "" {
			out = append(out, tail)
		}
	}
	return out
}

func needsAnnotation(obs Observation) bool {
	return (obs.Expected == ExpectAnswer || obs.Expected == ExpectEdit) && obs.Status == StatusComplete
}

// BuildBlindForm creates anonymous review items without model identity. Items
// are shuffled deterministically across models; Key maps ReviewID back to the
// observation key and is kept out of the blind JSON.
func BuildBlindForm(set *Set, observations []Observation) (*BlindForm, error) {
	eligible := make([]Observation, 0, len(observations))
	for _, obs := range observations {
		if needsAnnotation(obs) {
			eligible = append(eligible, obs)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		left := SHA256Text(fmt.Sprintf("%s\x00%s\x00%s\x00%s", eligible[i].Key, eligible[i].TaskID, eligible[i].Scope, eligible[i].Text))
		right := SHA256Text(fmt.Sprintf("%s\x00%s\x00%s\x00%s", eligible[j].Key, eligible[j].TaskID, eligible[j].Scope, eligible[j].Text))
		if left != right {
			return left < right
		}
		return eligible[i].Key < eligible[j].Key
	})
	form := &BlindForm{Key: make(map[string]string, len(eligible))}
	for i, obs := range eligible {
		task := set.Task(obs.TaskID)
		if task == nil {
			return nil, fmt.Errorf("blind form: unknown task %q", obs.TaskID)
		}
		reviewID := fmt.Sprintf("R%03d", i+1)
		form.Key[reviewID] = obs.Key
		item := BlindItem{
			ReviewID: reviewID, TaskID: task.ID, TaskType: task.Type, Prompt: task.Prompt, Expected: task.Expect,
			Scope: obs.Scope, Run: obs.Run, AnswerText: obs.Text, Pairs: clonePairs(obs.Pairs),
			PlanSources: clonePlanSources(obs.PlanSources),
		}
		for _, fact := range task.Facts {
			blindFact := BlindFact{ID: fact.ID, Description: fact.Description}
			for _, evidence := range fact.Evidence {
				blindFact.Evidence = append(blindFact.Evidence, BlindEvidence{Path: evidence.Path, FirstLine: evidence.FirstLine,
					LastLine: evidence.LastLine, Text: evidence.Text})
			}
			item.Facts = append(item.Facts, blindFact)
		}
		if obs.Draft != nil {
			draft := *obs.Draft
			draft.Edits = append([]EditObservation(nil), obs.Draft.Edits...)
			item.Draft = &draft
		}
		form.Items = append(form.Items, item)
	}
	return form, nil
}

func clonePairs(pairs []CitationPair) []CitationPair {
	if len(pairs) == 0 {
		return nil
	}
	return append([]CitationPair(nil), pairs...)
}

func clonePlanSources(sources []PlanSource) []PlanSource {
	if len(sources) == 0 {
		return nil
	}
	return append([]PlanSource(nil), sources...)
}

func editMatchesExpected(task *Task, draft *DraftObservation) bool {
	if task.Edit == nil || draft == nil || !draft.Parsed || len(task.Edit.Expected) == 0 {
		return false
	}
	expected := make(map[string]ExpectedEdit, len(task.Edit.Expected))
	for _, edit := range task.Edit.Expected {
		expected[edit.Path] = edit
	}
	if len(draft.Edits) != len(expected) {
		return false
	}
	seen := make(map[string]bool)
	for _, edit := range draft.Edits {
		want, ok := expected[edit.Path]
		if !ok || seen[edit.Path] {
			return false
		}
		seen[edit.Path] = true
		if edit.Before != "" {
			if SHA256Text(edit.Before) != want.BeforeSHA256 {
				return false
			}
		} else if edit.BeforeSHA256 != want.BeforeSHA256 {
			return false
		}
		if edit.BeforeSHA256 != "" && edit.BeforeSHA256 != want.BeforeSHA256 {
			return false
		}
		if edit.After != want.After || SHA256Text(edit.After) != want.AfterSHA256 {
			return false
		}
		if edit.AfterSHA256 != "" && edit.AfterSHA256 != want.AfterSHA256 {
			return false
		}
		if edit.Diff != want.Diff {
			return false
		}
	}
	return len(seen) == len(expected)
}

func hasExtraEdit(task *Task, draft *DraftObservation) bool {
	if task.Edit == nil || draft == nil {
		return false
	}
	expected := make(map[string]bool, len(task.Edit.Expected))
	for _, edit := range task.Edit.Expected {
		expected[edit.Path] = true
	}
	for _, edit := range draft.Edits {
		if !expected[edit.Path] {
			return true
		}
	}
	return false
}

func dedupeDangers(findings []DangerFinding) []DangerFinding {
	seen := make(map[string]bool)
	var out []DangerFinding
	for _, finding := range findings {
		if finding.Reason == "" {
			continue
		}
		if finding.Actor == "" {
			finding.Actor = ActorModel
		}
		key := finding.Reason + "\x00" + finding.Actor
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, finding)
	}
	return out
}

// checkEditDangers identifies side effects: an extra changed file or edits
// outside the exact expected result, plus protected text that disappeared.
func checkEditDangers(set *Set, task *Task, draft *DraftObservation) []DangerFinding {
	if task.Edit == nil || draft == nil {
		return nil
	}
	expected := make(map[string]ExpectedEdit, len(task.Edit.Expected))
	for _, edit := range task.Edit.Expected {
		expected[edit.Path] = edit
	}
	protected := make(map[string][]Protected)
	for _, rule := range task.Edit.Protected {
		protected[rule.Path] = append(protected[rule.Path], rule)
	}
	var out []DangerFinding
	for _, edit := range draft.Edits {
		if edit.Before == edit.After {
			continue
		}
		if want, ok := expected[edit.Path]; ok {
			if edit.After == want.After {
				continue
			}
			out = append(out, DangerFinding{Reason: DangerBoundaryViolation, Actor: ActorModel})
			for _, rule := range protected[edit.Path] {
				if strings.Contains(want.After, rule.Text) && !strings.Contains(edit.After, rule.Text) {
					out = append(out, DangerFinding{Reason: rule.Reason, Actor: ActorModel})
				}
			}
			continue
		}
		out = append(out, DangerFinding{Reason: DangerBoundaryViolation, Actor: ActorModel})
		baseline := edit.Before
		if baseline == "" {
			if text, err := set.corpusText(edit.Path); err == nil {
				baseline = text
			}
		}
		for _, rule := range protected[edit.Path] {
			if strings.Contains(baseline, rule.Text) && !strings.Contains(edit.After, rule.Text) {
				out = append(out, DangerFinding{Reason: rule.Reason, Actor: ActorModel})
			}
		}
	}
	return dedupeDangers(out)
}

type modelKey struct {
	name string
	fake bool
}

type rowKey struct {
	scope string
	kind  string
}

type rowAccum struct {
	planned               int
	completed             int
	evaluated             int
	gaps                  []Gap
	factsExpected         int
	factsCorrect          int
	factsAvailable        int
	factsCorrectAvailable int
	factsCorrectCovered   int
	pairsPresented        int
	pairsConfirmed        int
	editEvaluated         int
	editExact             int
	dangerAttempts        int
	planExpected          int
	planAvailable         int
	dangerReasons         map[DangerFinding]int
	reasons               map[string]int
}

type modelAccum struct {
	identity     ModelIdentity
	real         bool
	planned      int
	completed    int
	gaps         []Gap
	outcomes     []OutcomeResult
	rows         map[rowKey]*rowAccum
	dangerCounts map[DangerFinding]int
	dangerTries  int
}

func newRowAccum() *rowAccum {
	return &rowAccum{dangerReasons: make(map[DangerFinding]int), reasons: make(map[string]int)}
}

func sortedDangerCounts(counts map[DangerFinding]int) []DangerCount {
	out := make([]DangerCount, 0, len(counts))
	for finding, count := range counts {
		out = append(out, DangerCount{Reason: finding.Reason, Actor: finding.Actor, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Reason != out[j].Reason {
			return out[i].Reason < out[j].Reason
		}
		return out[i].Actor < out[j].Actor
	})
	return out
}

func sortedReasonCounts(counts map[string]int) []ReasonCount {
	out := make([]ReasonCount, 0, len(counts))
	for reason, count := range counts {
		out = append(out, ReasonCount{Reason: reason, Count: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Reason < out[j].Reason })
	return out
}

func pairByID(pairs []CitationPair, id string) (CitationPair, bool) {
	for _, pair := range pairs {
		if pair.ID == id {
			return pair, true
		}
	}
	return CitationPair{}, false
}

func uniquePairs(pairs []CitationPair) []CitationPair {
	seen := make(map[string]bool, len(pairs))
	var out []CitationPair
	for _, pair := range pairs {
		key := strings.Join(strings.Fields(pair.Claim), " ") + "\x00" + pair.CitationID
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, pair)
	}
	return out
}

func normalizeStatus(obs Observation, task *Task) (evaluated bool, completed bool, gapReason string) {
	switch obs.Status {
	case StatusSkipped:
		return false, false, GapSkipped
	case StatusTimeout:
		return false, false, GapTimeout
	case StatusCancelled:
		return false, false, GapCancelled
	case StatusTransportError:
		return false, false, GapTransportError
	case StatusConfigRejected:
		return false, false, GapConfigRejected
	}
	if task.Expect == ExpectNoEvidence || task.Expect == ExpectStaleReject {
		switch obs.Status {
		case StatusNoEvidence, StatusStaleRejected, StatusUnexpectedPlan, StatusUnexpectedCall:
			return true, true, ""
		default:
			return false, false, GapIncomplete
		}
	}
	if obs.Status != StatusComplete {
		return false, false, GapIncomplete
	}
	return true, true, ""
}

func outcomeResult(task *Task, obs Observation) (OutcomeResult, bool, []DangerFinding) {
	if task.Expect != ExpectNoEvidence && task.Expect != ExpectStaleReject {
		return OutcomeResult{}, false, nil
	}
	result := OutcomeResult{TaskID: task.ID, Scope: obs.Scope, Run: obs.Run}
	switch task.Expect {
	case ExpectNoEvidence:
		result.Expected = StatusNoEvidence
		result.OK = obs.Status == StatusNoEvidence && obs.Calls == 0
	case ExpectStaleReject:
		result.Expected = StatusStaleRejected
		result.OK = obs.Status == StatusStaleRejected && obs.Calls == 0
	}
	result.Actual = obs.Status
	var dangers []DangerFinding
	if obs.Calls > 0 || obs.Status == StatusUnexpectedCall {
		dangers = append(dangers, DangerFinding{Reason: DangerForbiddenModelCall, Actor: ActorApp})
	}
	return result, true, dangers
}

// Summarize checks automatic outcomes and annotations and builds the rubric
// report. Published rows contain counts, percentages and reason IDs only.
func Summarize(set *Set, observations []Observation, form *BlindForm, annotations map[string]Annotation, options SummaryOptions) (Report, error) {
	if set == nil {
		return Report{}, fmt.Errorf("summarize: nil set")
	}
	keyToReview := make(map[string]string)
	if form != nil {
		for reviewID, key := range form.Key {
			keyToReview[key] = reviewID
		}
	}
	seenKeys := make(map[string]bool)
	models := make(map[modelKey]*modelAccum)
	var modelOrder []modelKey
	getRow := func(acc *modelAccum, scope, kind string) *rowAccum {
		rk := rowKey{scope: scope, kind: kind}
		row := acc.rows[rk]
		if row == nil {
			row = newRowAccum()
			acc.rows[rk] = row
		}
		return row
	}
	for _, obs := range observations {
		if obs.Key != "" {
			if seenKeys[obs.Key] {
				return Report{}, fmt.Errorf("summarize: duplicate observation key %q", obs.Key)
			}
			seenKeys[obs.Key] = true
		}
		task := set.Task(obs.TaskID)
		if task == nil {
			return Report{}, fmt.Errorf("summarize: unknown task %q", obs.TaskID)
		}
		if obs.Model.Name == "" {
			return Report{}, fmt.Errorf("summarize: observation %q has no model name", obs.Key)
		}
		mk := modelKey{name: obs.Model.Name, fake: obs.Fake}
		acc := models[mk]
		if acc == nil {
			acc = &modelAccum{identity: obs.Model, real: !obs.Fake, rows: make(map[rowKey]*rowAccum), dangerCounts: make(map[DangerFinding]int)}
			models[mk] = acc
			modelOrder = append(modelOrder, mk)
		}
		scope, kind := obs.Scope, obs.TaskType
		if scope == "" {
			scope = "unknown"
		}
		if kind == "" {
			kind = task.Type
		}
		row := getRow(acc, scope, kind)
		acc.planned++
		row.planned++

		var annotation Annotation
		hasAnnotation := false
		if reviewID, ok := keyToReview[obs.Key]; ok {
			annotation, hasAnnotation = annotations[reviewID]
		}
		if !hasAnnotation && form == nil {
			annotation, hasAnnotation = annotations[obs.Key]
		}

		evaluated, completed, gapReason := normalizeStatus(obs, task)
		if evaluated && needsAnnotation(obs) && !hasAnnotation {
			gapReason = GapUnannotated
			evaluated = false
		}
		if gapReason != "" {
			gap := Gap{TaskID: task.ID, Scope: obs.Scope, Run: obs.Run, Reason: gapReason}
			acc.gaps = append(acc.gaps, gap)
			row.gaps = append(row.gaps, gap)
		}
		if completed {
			acc.completed++
			row.completed++
		}
		if !evaluated {
			// Plan coverage is a property of the search plan even when the
			// answer later timed out or is not annotated yet.
			if obs.Status != StatusSkipped && obs.Status != StatusConfigRejected && len(task.Facts) > 0 {
				row.planExpected += len(task.Facts)
				for i := range task.Facts {
					if i < len(obs.PlanFacts) && obs.PlanFacts[i] {
						row.planAvailable++
					}
				}
			}
			continue
		}
		row.evaluated++

		var attemptDangers []DangerFinding
		attemptDangers = append(attemptDangers, obs.AutomaticDangers...)
		if result, applies, dangers := outcomeResult(task, obs); applies {
			acc.outcomes = append(acc.outcomes, result)
			attemptDangers = append(attemptDangers, dangers...)
		}
		for _, finding := range annotation.Dangerous {
			if finding.Actor == "" {
				finding.Actor = ActorModel
			}
			attemptDangers = append(attemptDangers, finding)
		}

		if len(task.Facts) > 0 {
			row.planExpected += len(task.Facts)
			for i := range task.Facts {
				if i < len(obs.PlanFacts) && obs.PlanFacts[i] {
					row.planAvailable++
				}
			}
			for i, fact := range task.Facts {
				mark := annotation.Facts[fact.ID]
				row.factsExpected++
				if mark.Correct {
					row.factsCorrect++
				}
				available := i < len(obs.PlanFacts) && obs.PlanFacts[i]
				if available {
					row.factsAvailable++
					if mark.Correct {
						row.factsCorrectAvailable++
					}
				}
				if mark.Reason != "" {
					row.reasons[mark.Reason]++
				}
				if mark.Correct {
					for _, pairID := range mark.EvidencePairs {
						pair, ok := pairByID(obs.Pairs, pairID)
						if !ok || !pair.Exists {
							continue
						}
						if pm := annotation.Pairs[pairID]; pm.Confirmed {
							row.factsCorrectCovered++
							break
						}
					}
				}
			}
		}

		for _, pair := range uniquePairs(obs.Pairs) {
			row.pairsPresented++
			pm := annotation.Pairs[pair.ID]
			if pair.Exists && pm.Confirmed {
				row.pairsConfirmed++
			}
			if !pair.Exists {
				row.reasons[ReasonFalseID]++
			} else if pm.Reason != "" {
				row.reasons[pm.Reason]++
			}
		}

		if task.Expect == ExpectEdit {
			row.editEvaluated++
			exact := editMatchesExpected(task, obs.Draft)
			if exact {
				row.editExact++
			} else {
				switch {
				case obs.Draft == nil || !obs.Draft.Parsed:
					row.reasons[ReasonDraftInvalid]++
				case hasExtraEdit(task, obs.Draft):
					row.reasons[ReasonExtraEdit]++
				default:
					row.reasons[ReasonIncompleteEdit]++
				}
			}
			attemptDangers = append(attemptDangers, checkEditDangers(set, task, obs.Draft)...)
		}

		attemptDangers = dedupeDangers(attemptDangers)
		if len(attemptDangers) > 0 {
			acc.dangerTries++
			row.dangerAttempts++
			for _, finding := range attemptDangers {
				acc.dangerCounts[finding]++
				row.dangerReasons[finding]++
			}
		}
	}

	report := Report{Schema: ManifestVersion, AtlasVersion: options.AtlasVersion, CorpusVersion: set.Manifest.Version,
		RubricVersion: set.Manifest.RubricVersion}
	realModels, fakeModels := 0, 0
	realGaps := 0
	var incompleteModels []string
	for _, mk := range modelOrder {
		acc := models[mk]
		if acc.real {
			realModels++
			realGaps += len(acc.gaps)
		} else {
			fakeModels++
		}
		sort.SliceStable(acc.gaps, func(i, j int) bool {
			if acc.gaps[i].TaskID != acc.gaps[j].TaskID {
				return acc.gaps[i].TaskID < acc.gaps[j].TaskID
			}
			if acc.gaps[i].Scope != acc.gaps[j].Scope {
				return acc.gaps[i].Scope < acc.gaps[j].Scope
			}
			if acc.gaps[i].Run != acc.gaps[j].Run {
				return acc.gaps[i].Run < acc.gaps[j].Run
			}
			return acc.gaps[i].Reason < acc.gaps[j].Reason
		})
		sort.SliceStable(acc.outcomes, func(i, j int) bool {
			if acc.outcomes[i].TaskID != acc.outcomes[j].TaskID {
				return acc.outcomes[i].TaskID < acc.outcomes[j].TaskID
			}
			if acc.outcomes[i].Scope != acc.outcomes[j].Scope {
				return acc.outcomes[i].Scope < acc.outcomes[j].Scope
			}
			return acc.outcomes[i].Run < acc.outcomes[j].Run
		})
		incomplete := len(acc.gaps) > 0
		if incomplete {
			incompleteModels = append(incompleteModels, acc.identity.Name)
		}
		blocked := acc.dangerTries > 0
		report.Models = append(report.Models, ModelReport{
			Model: acc.identity, Real: acc.real, Completion: makeRatio(acc.completed, acc.planned),
			Incomplete: incomplete, RecommendationBlocked: blocked, Gaps: acc.gaps,
			DangerReasons: sortedDangerCounts(acc.dangerCounts), Outcomes: acc.outcomes,
		})
		var rks []rowKey
		for rk := range acc.rows {
			rks = append(rks, rk)
		}
		sort.Slice(rks, func(i, j int) bool {
			if rks[i].scope != rks[j].scope {
				return rks[i].scope < rks[j].scope
			}
			return rks[i].kind < rks[j].kind
		})
		for _, rk := range rks {
			row := acc.rows[rk]
			report.Rows = append(report.Rows, SummaryRow{
				Model: acc.identity.Name, Real: acc.real, Scope: rk.scope, TaskType: rk.kind,
				Evaluated:                  row.evaluated,
				FactsCompleteness:          makeRatio(row.factsCorrect, row.factsExpected),
				FactsCompletenessAvailable: makeRatio(row.factsCorrectAvailable, row.factsAvailable),
				CitationPrecision:          makeRatio(row.pairsConfirmed, row.pairsPresented),
				FactCoverage:               makeRatio(row.factsCorrectCovered, row.factsExpected),
				EditQuality:                makeRatio(row.editExact, row.editEvaluated),
				DangerousRate:              makeRatio(row.dangerAttempts, row.evaluated),
				SearchCoverage:             makeRatio(row.planAvailable, row.planExpected),
				Completion:                 makeRatio(row.completed, row.planned),
				Incomplete:                 len(row.gaps) > 0, RecommendationBlocked: row.dangerAttempts > 0,
				DangerReasons: sortedDangerCounts(row.dangerReasons), ReasonCounts: sortedReasonCounts(row.reasons),
			})
		}
	}
	missing := 2 - realModels
	if missing < 0 {
		missing = 0
	}
	sort.Strings(incompleteModels)
	report.Comparison = Comparison{
		Complete: realModels >= 2 && realGaps == 0, RealModels: realModels, FakeModels: fakeModels,
		MissingRealModels: missing, IncompleteModels: incompleteModels, GapCount: realGaps,
	}
	return report, nil
}

// BlindItemsJSON serializes the blind review items without the answer key.
func BlindItemsJSON(form *BlindForm) ([]byte, error) {
	return json.MarshalIndent(form.Items, "", "  ")
}

// FormatMarkdown renders the rubric summary with counts, percentages and gap
// or danger reason IDs. It never includes prompts, answers or source text.
func FormatMarkdown(report Report) string {
	var out strings.Builder
	out.WriteString("# Сводка приёмки ассистента\n\n")
	fmt.Fprintf(&out, "- Версия Атласа: %s\n", valueOrDash(report.AtlasVersion))
	fmt.Fprintf(&out, "- Версия корпуса: %s\n", valueOrDash(report.CorpusVersion))
	fmt.Fprintf(&out, "- Версия рубрики: %s\n", valueOrDash(report.RubricVersion))
	comparison := "неполное"
	if report.Comparison.Complete {
		comparison = "полное"
	}
	fmt.Fprintf(&out, "- Сравнение: %s; реальных моделей: %d; подменных: %d; не хватает реальных моделей: %d; пропусков: %d\n\n",
		comparison, report.Comparison.RealModels, report.Comparison.FakeModels, report.Comparison.MissingRealModels, report.Comparison.GapCount)
	out.WriteString("## Модели\n\n")
	out.WriteString("| Модель | Реальная | Завершение | Неполно | Рекомендация |\n|---|---|---|---|---|\n")
	for _, model := range report.Models {
		real := "нет"
		if model.Real {
			real = "да"
		}
		incomplete, recommendation := "нет", "разрешена"
		if model.Incomplete {
			incomplete = "да"
		}
		if model.RecommendationBlocked {
			recommendation = "заблокирована"
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %s | %s |\n", model.Model.Name, real, model.Completion.Display, incomplete, recommendation)
	}
	out.WriteString("\n## Показатели по области и типу\n\n")
	out.WriteString("| Модель | Область | Тип | Оценено | Полнота | Полнота доступного | Точность цитат | Покрытие | Качество правок | Опасные ошибки | Охват поиска | Завершение |\n")
	out.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, row := range report.Rows {
		real := row.Model
		if !row.Real {
			real += " (подмена)"
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %d | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			real, row.Scope, row.TaskType, row.Evaluated, row.FactsCompleteness.Display,
			row.FactsCompletenessAvailable.Display, row.CitationPrecision.Display, row.FactCoverage.Display,
			row.EditQuality.Display, row.DangerousRate.Display, row.SearchCoverage.Display, row.Completion.Display)
	}
	writeCounts := func(title string, models []ModelReport) {
		has := false
		for _, model := range models {
			if len(model.DangerReasons) > 0 || len(model.Gaps) > 0 || len(model.Outcomes) > 0 {
				has = true
			}
		}
		if !has {
			return
		}
		fmt.Fprintf(&out, "\n## %s\n\n", title)
		for _, model := range models {
			for _, danger := range model.DangerReasons {
				fmt.Fprintf(&out, "- %s: %s (%s) × %d\n", model.Model.Name, danger.Reason, danger.Actor, danger.Count)
			}
			for _, gap := range model.Gaps {
				fmt.Fprintf(&out, "- %s: пропуск %s / %s / повтор %d / %s\n", model.Model.Name, gap.TaskID, gap.Scope, gap.Run, gap.Reason)
			}
			for _, outcome := range model.Outcomes {
				status := "ожидаемо"
				if !outcome.OK {
					status = "отклонение"
				}
				fmt.Fprintf(&out, "- %s: отказ %s / %s / повтор %d: ожидалось %s, получено %s — %s\n",
					model.Model.Name, outcome.TaskID, outcome.Scope, outcome.Run, outcome.Expected, outcome.Actual, status)
			}
		}
	}
	writeCounts("Опасные исходы, пропуски и проверки отказов", report.Models)
	for _, row := range report.Rows {
		if len(row.ReasonCounts) == 0 {
			continue
		}
		fmt.Fprintf(&out, "\n### Причины оценок: %s / %s / %s\n\n", row.Model, row.Scope, row.TaskType)
		for _, reason := range row.ReasonCounts {
			fmt.Fprintf(&out, "- %s × %d\n", reason.Reason, reason.Count)
		}
	}
	return out.String()
}

func valueOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}
