package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	ErrContextSelection   = errors.New("selected chat replies invalid")
	ErrContextUnavailable = errors.New("selected chat replies cannot be verified")
	ErrContextExcluded    = errors.New("selected chat reply depends on an excluded source")
	ErrContinuityChanged  = errors.New("source verification changed")
	ErrContinuityRequired = errors.New("source changes require acknowledgement")
)

type ContextReply struct {
	RequestID string `json:"requestId"`
	Ordinal   int    `json:"ordinal"`
	Question  string `json:"question"`
	Answer    string `json:"answer"`
	Masked    bool   `json:"masked,omitempty"`
}

type ContinuationIssue struct {
	RequestID string `json:"requestId"`
	Ordinal   int    `json:"ordinal"`
	State     string `json:"state"`
	Reason    string `json:"reason"`
	Path      string `json:"path,omitempty"`
}

type ContinuityWarning struct {
	Digest string              `json:"digest"`
	Issues []ContinuationIssue `json:"issues"`
}

type ChatVerification struct {
	ChatID         string              `json:"chatId"`
	Digest         string              `json:"digest"`
	Issues         []ContinuationIssue `json:"issues"`
	CheckedSources int                 `json:"checkedSources"`
	UniqueSources  int                 `json:"uniqueSources"`
	Running        bool                `json:"running"`
	Cancelled      bool                `json:"cancelled"`
}

type sourceVerification struct {
	state    string
	reason   string
	hidePath bool
}

type verificationContext struct {
	privacy        vault.PrivacyState
	privacyValid   bool
	privacyChecked bool
	gitRanges      map[string][]DiffFile
	gitErrors      map[string]error
	sourceCache    map[string]sourceVerification
}

func (s *Service) currentPrivacy() (vault.PrivacyState, bool) {
	if !s.options.privacyChecks {
		return vault.PrivacyState{Folders: []vault.PrivacyEntry{}}, true
	}
	if s.options.privacy == nil {
		return vault.PrivacyState{Folders: []vault.PrivacyEntry{}}, false
	}
	state, err := s.options.privacy()
	if err != nil || state.NeedsReview {
		return state, false
	}
	return state, true
}

func privacyFingerprint(state vault.PrivacyState, valid bool) string {
	if !valid {
		return "invalid"
	}
	return state.Fingerprint()
}

func newVerificationContext(s *Service) *verificationContext {
	state, valid := s.currentPrivacy()
	return &verificationContext{privacy: state, privacyValid: valid, privacyChecked: s.options.privacyChecks,
		gitRanges: map[string][]DiffFile{}, gitErrors: map[string]error{}, sourceCache: map[string]sourceVerification{}}
}

func sourceCacheKey(ex HistoryExchange, source Source) string {
	text := source.Text
	if len(text) > 256 {
		sum := sha256.Sum256([]byte(text))
		text = hex.EncodeToString(sum[:])
	}
	return fmt.Sprintf("%s\x00%s\x00%s\x00%t\x00%s\x00%s\x00%s", ex.Plan.Mode, source.Path, source.Revision,
		source.Draft, ex.FromCommit, ex.ToCommit, text)
}

func (v *verificationContext) checkSource(ctx context.Context, s *Service, ex HistoryExchange, source Source) (sourceVerification, error) {
	if err := ctx.Err(); err != nil {
		return sourceVerification{}, err
	}
	key := sourceCacheKey(ex, source)
	if result, ok := v.sourceCache[key]; ok {
		return result, nil
	}
	result := v.evalSource(ctx, s, ex, source)
	if err := ctx.Err(); err != nil {
		return sourceVerification{}, err
	}
	v.sourceCache[key] = result
	return result, nil
}

func (v *verificationContext) evalSource(ctx context.Context, s *Service, ex HistoryExchange, source Source) sourceVerification {
	if source.Path == "" {
		return sourceVerification{state: "unverifiable", reason: "У источника не указан путь."}
	}
	if v.privacyChecked {
		if !v.privacyValid {
			return sourceVerification{state: "unverifiable", reason: "Правила приватности профиля недоступны для проверки.", hidePath: true}
		}
		if v.privacy.Covers(source.Path) {
			return sourceVerification{state: "policy", reason: "Источник исключён правилами профиля.", hidePath: true}
		}
	}
	if source.Draft {
		return sourceVerification{state: "unverifiable", reason: "Выделение черновика недоступно для сверки."}
	}
	if ex.Plan.Mode == ModeChangeReview {
		if ex.FromCommit == "" || ex.ToCommit == "" {
			return sourceVerification{state: "unverifiable", reason: "Не указан диапазон версий Git."}
		}
		key := ex.FromCommit + "\x00" + ex.ToCommit
		files, cached := v.gitRanges[key]
		if !cached {
			if s.changes == nil {
				v.gitErrors[key] = errors.New("git unavailable")
			} else {
				var readErr error
				files, readErr = s.changes.ChangeRange(ctx, ex.FromCommit, ex.ToCommit)
				if readErr != nil {
					v.gitErrors[key] = readErr
				} else {
					v.gitRanges[key] = files
				}
			}
		}
		if readErr, failed := v.gitErrors[key]; failed && readErr != nil {
			return sourceVerification{state: "unverifiable", reason: "Диапазон Git недоступен или доверие к репозиторию отозвано."}
		}
		for _, file := range files {
			if file.Path == source.Path && file.Diff == source.Text {
				return sourceVerification{state: "current"}
			}
		}
		return sourceVerification{state: "changed", reason: "Diff в диапазоне Git изменился после ответа."}
	}
	if source.Revision == "" {
		return sourceVerification{state: "unverifiable", reason: "У источника нет ревизии для сверки."}
	}
	state, err := citationState(ctx, s.retrieval.files, source)
	if err != nil {
		if ctx.Err() != nil {
			return sourceVerification{state: "unverifiable", reason: "Проверка отменена."}
		}
		return sourceVerification{state: "unverifiable", reason: "Источник недоступен для проверки."}
	}
	switch state.State {
	case "current":
		return sourceVerification{state: "current"}
	case "changed":
		return sourceVerification{state: "changed", reason: "Источник изменился после ответа."}
	case "missing":
		return sourceVerification{state: "deleted", reason: "Источник удалён."}
	case "draft":
		return sourceVerification{state: "unverifiable", reason: "Выделение черновика недоступно для сверки."}
	default:
		return sourceVerification{state: "unverifiable", reason: "Источник недоступен для проверки."}
	}
}

func continuityDigest(issues []ContinuationIssue) string {
	if len(issues) == 0 {
		return ""
	}
	data, _ := json.Marshal(issues)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type uniqueSourceCheck struct {
	exchange HistoryExchange
	source   Source
}

func uniqueSourceChecks(exchanges []HistoryExchange) []uniqueSourceCheck {
	seen := map[string]bool{}
	var list []uniqueSourceCheck
	for _, ex := range exchanges {
		for _, source := range ex.Plan.Sources {
			key := sourceCacheKey(ex, source)
			if seen[key] {
				continue
			}
			seen[key] = true
			list = append(list, uniqueSourceCheck{exchange: ex, source: source})
		}
	}
	return list
}

func (s *Service) verifyChatSources(ctx context.Context, chatID string, progress func(done, total int)) (ChatVerification, error) {
	if s.store == nil {
		return ChatVerification{}, ErrHistoryUnavailable
	}
	if !validUUID(chatID) {
		return ChatVerification{}, ErrChatNotFound
	}
	exchanges, err := s.store.AllExchanges(ctx, chatID)
	if err != nil {
		return ChatVerification{}, err
	}
	return s.verifyExchangeSet(ctx, exchanges, progress)
}

func (s *Service) verifyExchangeSet(ctx context.Context, exchanges []HistoryExchange, progress func(done, total int)) (ChatVerification, error) {
	verification := newVerificationContext(s)
	checks := uniqueSourceChecks(exchanges)
	states := make(map[string]sourceVerification, len(checks))
	total := len(checks)
	if progress != nil {
		progress(0, total)
	}
	for index, check := range checks {
		if err := ctx.Err(); err != nil {
			return ChatVerification{}, err
		}
		result, err := verification.checkSource(ctx, s, check.exchange, check.source)
		if err != nil {
			return ChatVerification{}, err
		}
		states[sourceCacheKey(check.exchange, check.source)] = result
		if progress != nil {
			progress(index+1, total)
		}
	}
	result := ChatVerification{ChatID: "", Issues: []ContinuationIssue{}, CheckedSources: total, UniqueSources: total}
	for _, ex := range exchanges {
		for _, source := range ex.Plan.Sources {
			state := states[sourceCacheKey(ex, source)]
			if state.state == "current" {
				continue
			}
			issue := ContinuationIssue{RequestID: ex.Answer.RequestID, Ordinal: ex.Ordinal, State: state.state,
				Reason: state.reason}
			if !state.hidePath {
				issue.Path = source.Path
			}
			result.Issues = append(result.Issues, issue)
		}
	}
	result.Digest = continuityDigest(result.Issues)
	return result, nil
}

func (s *Service) chatContinuity(ctx context.Context, chatID string) (*ContinuityWarning, error) {
	if s.store == nil || chatID == "" || !validUUID(chatID) {
		return nil, nil
	}
	verification, err := s.verifyChatSources(ctx, chatID, nil)
	if err != nil {
		return nil, err
	}
	if len(verification.Issues) == 0 {
		return nil, nil
	}
	return &ContinuityWarning{Digest: verification.Digest, Issues: verification.Issues}, nil
}

type contextBundle struct {
	messages        []message
	replies         []ContextReply
	ids             []string
	dependencyPaths []string
	closure         []HistoryExchange
}

func sanitizeHistoryCitations(text string) string {
	return citationPattern.ReplaceAllStringFunc(text, func(match string) string {
		trimmed := strings.TrimSuffix(strings.TrimPrefix(match, "["), "]")
		return "[history:" + trimmed + "]"
	})
}

func (s *Service) sourcePolicyAllows(question Question, source Source) bool {
	if question.paths != nil && !question.paths.Permits(source.Path) {
		return false
	}
	if question.Folder != "" && !pathWithin(source.Path, question.Folder) {
		return false
	}
	if question.File != "" && !strings.EqualFold(source.Path, question.File) {
		return false
	}
	return true
}

func pathWithin(name, directory string) bool {
	if directory == "" || directory == "." {
		return true
	}
	name = strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	directory = strings.ToLower(strings.ReplaceAll(directory, "\\", "/"))
	return name == directory || strings.HasPrefix(name, directory+"/")
}

func (s *Service) buildContext(ctx context.Context, question Question, config profile) (contextBundle, error) {
	if len(question.ContextRequestIDs) == 0 {
		return contextBundle{}, nil
	}
	if s.store == nil {
		return contextBundle{}, ErrHistoryUnavailable
	}
	if !validUUID(question.ChatID) {
		return contextBundle{}, ErrContextSelection
	}
	if len(question.ContextRequestIDs) > 24 {
		return contextBundle{}, ErrContextSelection
	}
	exchanges, err := s.store.AllExchanges(ctx, question.ChatID)
	if err != nil {
		if errors.Is(err, ErrChatNotFound) {
			return contextBundle{}, ErrContextSelection
		}
		return contextBundle{}, err
	}
	if len(exchanges) > 2000 {
		return contextBundle{}, ErrContextSelection
	}
	byID := make(map[string]HistoryExchange, len(exchanges))
	for _, ex := range exchanges {
		byID[ex.Answer.RequestID] = ex
	}
	selected := make([]string, 0, len(question.ContextRequestIDs))
	seenSelected := map[string]bool{}
	for _, id := range question.ContextRequestIDs {
		if !validUUID(id) || seenSelected[id] {
			return contextBundle{}, ErrContextSelection
		}
		seenSelected[id] = true
		if _, ok := byID[id]; !ok {
			return contextBundle{}, ErrContextSelection
		}
		selected = append(selected, id)
	}
	// Walk dependencies once. Missing, cyclic, or non-completed links make the
	// whole selection unusable.
	state := map[string]int{}
	var closureIDs []string
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return ErrContextSelection
		case 2:
			return nil
		}
		ex, ok := byID[id]
		if !ok || ex.Answer.Status != "complete" {
			return ErrContextSelection
		}
		state[id] = 1
		for _, dep := range ex.ContextRequestIDs {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = 2
		closureIDs = append(closureIDs, id)
		if len(closureIDs) > 64 {
			return ErrContextSelection
		}
		return nil
	}
	for _, id := range selected {
		if err := visit(id); err != nil {
			return contextBundle{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return contextBundle{}, err
	}
	// Verify every unique source of the closure in one pass, under current
	// privacy, scope and revision rules.
	verification := newVerificationContext(s)
	var dependencyPaths []string
	seenPaths := map[string]bool{}
	for _, id := range closureIDs {
		ex := byID[id]
		for _, source := range ex.Plan.Sources {
			if !s.sourcePolicyAllows(question, source) {
				return contextBundle{}, ErrContextUnavailable
			}
			if !seenPaths[strings.ToLower(source.Path)] {
				seenPaths[strings.ToLower(source.Path)] = true
				dependencyPaths = append(dependencyPaths, source.Path)
			}
			result, err := verification.checkSource(ctx, s, ex, source)
			if err != nil {
				if ctx.Err() != nil {
					return contextBundle{}, ctx.Err()
				}
				return contextBundle{}, ErrContextUnavailable
			}
			if result.state != "current" {
				return contextBundle{}, ErrContextUnavailable
			}
		}
	}
	selectedExchanges := make([]HistoryExchange, 0, len(selected))
	for _, id := range selected {
		selectedExchanges = append(selectedExchanges, byID[id])
	}
	sort.SliceStable(selectedExchanges, func(i, j int) bool {
		if selectedExchanges[i].Ordinal != selectedExchanges[j].Ordinal {
			return selectedExchanges[i].Ordinal < selectedExchanges[j].Ordinal
		}
		return selectedExchanges[i].Answer.RequestID < selectedExchanges[j].Answer.RequestID
	})
	bundle := contextBundle{ids: append([]string(nil), selected...), dependencyPaths: dependencyPaths,
		closure: append([]HistoryExchange(nil), selectedExchanges...)}
	for _, ex := range selectedExchanges {
		questionText := ex.Question
		answerText := ex.Answer.Text
		masked := false
		if config.ProfileID == RouterProfile {
			var questionMasked, answerMasked bool
			var err error
			questionText, questionMasked, err = reviewText(questionText)
			if err != nil {
				return contextBundle{}, err
			}
			answerText, answerMasked, err = reviewText(answerText)
			if err != nil {
				return contextBundle{}, err
			}
			masked = questionMasked || answerMasked
		}
		questionText = sanitizeHistoryCitations(questionText)
		answerText = sanitizeHistoryCitations(answerText)
		bundle.messages = append(bundle.messages,
			message{Role: "user", Content: questionText},
			message{Role: "assistant", Content: answerText})
		bundle.replies = append(bundle.replies, ContextReply{RequestID: ex.Answer.RequestID, Ordinal: ex.Ordinal,
			Question: questionText, Answer: answerText, Masked: masked})
	}
	return bundle, nil
}

func (s *Service) recheckPreparedContext(ctx context.Context, plan *prepared) error {
	if plan == nil || s.store == nil {
		return nil
	}
	currentState, valid := s.currentPrivacy()
	fingerprint := privacyFingerprint(currentState, valid)
	if plan.privacy != "" && plan.privacy != fingerprint {
		return ErrStale
	}
	if len(plan.contextIDs) == 0 {
		return nil
	}
	question := plan.scope
	question.ChatID = plan.chatID
	question.ContextRequestIDs = plan.contextIDs
	bundle, err := s.buildContext(ctx, question, plan.profile)
	if err != nil {
		return err
	}
	if len(bundle.messages) != len(plan.contextMessages) || len(bundle.replies) != len(plan.contextReplies) {
		return ErrContextUnavailable
	}
	for index := range bundle.messages {
		if bundle.messages[index] != plan.contextMessages[index] {
			return ErrContextUnavailable
		}
	}
	for index := range bundle.replies {
		if bundle.replies[index] != plan.contextReplies[index] {
			return ErrContextUnavailable
		}
	}
	return nil
}

func (s *Service) contextUsesPath(plan *prepared, path string) bool {
	for _, dependency := range plan.contextPaths {
		if strings.EqualFold(dependency, path) {
			return true
		}
	}
	return false
}

// --- Verification jobs with progress and cancellation ---

type chatVerifyJob struct {
	id       string
	chatID   string
	ctx      context.Context
	cancel   context.CancelFunc
	status   ChatVerifyStatus
	finished bool
}

type ChatVerifyStatus struct {
	JobID        string            `json:"jobId"`
	ChatID       string            `json:"chatId"`
	Status       string            `json:"status"`
	Done         int               `json:"done"`
	Total        int               `json:"total"`
	Verification *ChatVerification `json:"verification,omitempty"`
	Error        string            `json:"error,omitempty"`
}

func (s *Service) chatVerificationActive(chatID string) bool {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	for _, job := range s.verifyJobs {
		if job.chatID == chatID && !job.finished {
			return true
		}
	}
	return false
}

func (s *Service) publishVerify(job *chatVerifyJob, topic string, status ChatVerifyStatus) {
	if s.publish == nil || s.ctx.Err() != nil {
		return
	}
	s.publish(Event{SessionID: s.session, Topic: topic, JobID: job.id, Seq: 1, Data: EventData{
		Status: status.Status, Done: status.Done, Total: status.Total, Message: status.Error}})
}

func (s *Service) StartChatVerification(chatID string) (ChatVerifyStatus, error) {
	if err := s.historyReady(); err != nil {
		return ChatVerifyStatus{}, err
	}
	if !validUUID(chatID) {
		return ChatVerifyStatus{}, ErrChatNotFound
	}
	ctx, cancel := context.WithCancel(s.ctx)
	jobID := uuid.NewString()
	job := &chatVerifyJob{id: jobID, chatID: chatID, ctx: ctx, cancel: cancel,
		status: ChatVerifyStatus{JobID: jobID, ChatID: chatID, Status: "running"}}
	s.verifyMu.Lock()
	// Cancel older verification of the same chat so only the latest result can
	// drive a continuation warning.
	for _, previous := range s.verifyJobs {
		if previous.chatID == chatID && !previous.finished {
			previous.cancel()
		}
	}
	if len(s.verifyJobs) > 32 {
		for id, previous := range s.verifyJobs {
			if previous.finished {
				delete(s.verifyJobs, id)
			}
		}
	}
	s.verifyJobs[job.id] = job
	s.verifyMu.Unlock()
	output := job.status
	s.publishVerify(job, "chat.verify", output)
	s.mu.Lock()
	s.work.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.work.Done()
		defer cancel()
		progress := func(done, total int) {
			s.verifyMu.Lock()
			if !job.finished {
				job.status.Done, job.status.Total = done, total
			}
			current := job.status
			s.verifyMu.Unlock()
			output := ChatVerifyStatus{JobID: job.id, ChatID: chatID, Status: "running", Done: done, Total: total}
			_ = current
			s.publishVerify(job, "chat.verify", output)
		}
		verification, err := s.verifyChatSources(job.ctx, chatID, progress)
		s.verifyMu.Lock()
		job.finished = true
		if err != nil {
			if errors.Is(err, context.Canceled) || job.ctx.Err() != nil {
				job.status.Status = "cancelled"
				job.status.Error = "Проверка отменена."
			} else {
				job.status.Status = "failed"
				job.status.Error = "Не удалось проверить источники чата."
			}
		} else {
			verification.ChatID = chatID
			job.status.Status = "ready"
			job.status.Verification = &verification
		}
		final := job.status
		s.verifyMu.Unlock()
		s.publishVerify(job, "chat.verify.ready", final)
	}()
	return output, nil
}

func (s *Service) ChatVerifyStatus(jobID string) (ChatVerifyStatus, error) {
	if !validUUID(jobID) {
		return ChatVerifyStatus{}, ErrHistoryQuery
	}
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	job := s.verifyJobs[jobID]
	if job == nil {
		return ChatVerifyStatus{}, ErrHistoryQuery
	}
	return job.status, nil
}

func (s *Service) CancelChatVerification(jobID string) error {
	if !validUUID(jobID) {
		return ErrHistoryQuery
	}
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	job := s.verifyJobs[jobID]
	if job == nil {
		return ErrHistoryQuery
	}
	job.cancel()
	return nil
}

// triggerContinuation recomputes the current warning digest for a sent plan.
func (s *Service) verifyContinuityForPlan(ctx context.Context, plan *prepared) error {
	if s.store == nil || plan.chatID == "" || !validUUID(plan.chatID) {
		return nil
	}
	warning, err := s.chatContinuity(ctx, plan.chatID)
	if err != nil {
		return err
	}
	expected := ""
	if plan.continuity != nil {
		expected = plan.continuity.Digest
	}
	actual := ""
	if warning != nil {
		actual = warning.Digest
	}
	if expected != actual {
		return ErrContinuityChanged
	}
	return nil
}

var _ = time.Now
