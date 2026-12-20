package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

const (
	chatExportLimit = 4 << 20
)

var (
	ErrChatExportStale       = errors.New("chat export preview stale")
	ErrChatExportLimit       = errors.New("chat export limit exceeded")
	ErrChatExportDestination = errors.New("chat export destination invalid")
	ErrChatExportNameTaken   = errors.New("chat export destination exists")
	ErrChatExportUnavailable = errors.New("chat export unavailable")
)

type ChatExportPreview struct {
	ExportID    string   `json:"exportId"`
	ChatID      string   `json:"chatId"`
	Title       string   `json:"title"`
	DefaultName string   `json:"defaultName"`
	Markdown    string   `json:"markdown"`
	Bytes       int      `json:"bytes"`
	Included    int      `json:"included"`
	Excluded    int      `json:"excluded"`
	Warnings    []string `json:"warnings"`
}

type ChatExportResult struct {
	Saved     bool   `json:"saved"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Name      string `json:"name,omitempty"`
	Bytes     int    `json:"bytes,omitempty"`
}

type chatExportPlan struct {
	id          string
	chatID      string
	chatVersion int64
	digest      string
	defaultName string
	markdown    string
	bytes       int
	createdAt   time.Time
	used        bool
}

func WithExportRoots(root, profile string) Option {
	return func(o *serviceOptions) {
		o.exportRoots = append([]string(nil), root, profile)
	}
}

func exportSafeText(value string) string {
	escaped := html.EscapeString(value)
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`[`, `\[`,
		`]`, `\]`,
		`(`, `\(`,
		`)`, `\)`,
		"`", "\\`",
		`*`, `\*`,
		`_`, `\_`,
	)
	return replacer.Replace(escaped)
}

func exportStatusLabel(status string) string {
	switch status {
	case "complete":
		return "завершён"
	case "partial":
		return "неполный"
	case "cancelled":
		return "остановлен"
	case "failed":
		return "ошибка"
	case "interrupted":
		return "прерван"
	case "running":
		return "выполняется"
	default:
		return status
	}
}

func exportDefaultName(title string) string {
	var builder strings.Builder
	for _, r := range title {
		switch {
		case r < 32 || strings.ContainsRune(`<>:"/\|?*`, r):
			builder.WriteRune('_')
		case r == '\r' || r == '\n' || r == '\t':
			builder.WriteRune(' ')
		default:
			builder.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(strings.TrimRight(builder.String(), ". "))
	if clean == "" {
		clean = "chat"
	}
	runes := []rune(clean)
	if len(runes) > 80 {
		clean = string(runes[:80])
	}
	return clean + ".md"
}

func pathValidForExport(relative string) bool {
	if relative == "" || relative == "." || len(relative) > 1024 || strings.ContainsAny(relative, "\\\x00:") {
		return false
	}
	if !vault.IndexPathAllowed(relative) {
		return false
	}
	return true
}

// buildChatExport constructs a static Markdown export from one consistent chat
// snapshot. It excludes exchanges that touch private folders, draft snapshots,
// or whose transitive context provenance cannot be established.
func (s *Service) buildChatExport(ctx context.Context, chatID string) (chatExportPlan, error) {
	if err := s.historyReady(); err != nil {
		return chatExportPlan{}, err
	}
	if !validUUID(chatID) {
		return chatExportPlan{}, ErrChatNotFound
	}
	if s.chatBusy(chatID) {
		return chatExportPlan{}, ErrChatBusy
	}
	chat, err := s.store.GetChat(ctx, chatID)
	if err != nil {
		return chatExportPlan{}, err
	}
	exchanges, err := s.store.AllExchanges(ctx, chatID)
	if err != nil {
		return chatExportPlan{}, err
	}
	privacy, privacyValid := s.currentPrivacy()
	byID := make(map[string]HistoryExchange, len(exchanges))
	for _, ex := range exchanges {
		byID[ex.Answer.RequestID] = ex
	}
	ownValid := make(map[string]bool, len(exchanges))
	ownReason := make(map[string]string, len(exchanges))
	for _, ex := range exchanges {
		valid := privacyValid && len(ex.Plan.Sources) > 0
		reason := ""
		if !privacyValid {
			reason = "правила приватности профиля недоступны"
		} else if len(ex.Plan.Sources) == 0 {
			reason = "происхождение ответа не установлено"
		}
		if valid {
			for _, source := range ex.Plan.Sources {
				if source.Draft {
					valid, reason = false, "источником был несохранённый черновик"
					break
				}
				if !pathValidForExport(source.Path) || privacy.Covers(source.Path) {
					valid, reason = false, "источник исключён правилами профиля"
					break
				}
				if ex.Plan.Mode == ModeChangeReview && (ex.FromCommit == "" || ex.ToCommit == "" || !oid(ex.FromCommit) || !oid(ex.ToCommit)) {
					valid, reason = false, "происхождение диапазона Git не установлено"
					break
				}
			}
		}
		ownValid[ex.Answer.RequestID] = valid
		ownReason[ex.Answer.RequestID] = reason
	}
	memo := map[string]bool{}
	reasonMemo := map[string]string{}
	var validExchange func(string, map[string]bool) (bool, string)
	validExchange = func(id string, stack map[string]bool) (bool, string) {
		if value, ok := memo[id]; ok {
			return value, reasonMemo[id]
		}
		if stack[id] {
			memo[id], reasonMemo[id] = false, "циклическая зависимость контекста"
			return false, reasonMemo[id]
		}
		ex, ok := byID[id]
		if !ok {
			return false, "зависимость контекста отсутствует"
		}
		if !ownValid[id] {
			reason := ownReason[id]
			if reason == "" {
				reason = "происхождение не установлено"
			}
			return false, reason
		}
		stack[id] = true
		for _, dep := range ex.ContextRequestIDs {
			valid, reason := validExchange(dep, stack)
			if !valid {
				delete(stack, id)
				// Cache only concrete exchanges; missing IDs are not cached as
				// the reason may differ per parent.
				if _, exists := byID[id]; exists {
					memo[id], reasonMemo[id] = false, shortProvenanceReason(reason)
				}
				return false, shortProvenanceReason(reason)
			}
		}
		delete(stack, id)
		memo[id], reasonMemo[id] = true, ""
		return true, ""
	}
	allowed := make(map[string]bool, len(exchanges))
	for _, ex := range exchanges {
		valid, _ := validExchange(ex.Answer.RequestID, map[string]bool{})
		allowed[ex.Answer.RequestID] = valid
	}
	var builder strings.Builder
	title := strings.TrimSpace(chat.Title)
	if title == "" {
		title = historyDefaultTitle
	}
	fmt.Fprintf(&builder, "# %s\n\n", exportSafeText(title))
	builder.WriteString("> Статическая история чата Атласа. Содержимое снимков источников, ключи провайдеров, служебные данные и резервные версии правок не включены.\n\n")
	digest := sha256.New()
	fmt.Fprintf(digest, "chat:%s:%d:%s\n", chat.ID, chat.Version, chat.Title)
	fmt.Fprintf(digest, "privacy:%s\n", privacyFingerprint(privacy, privacyValid))
	included, excluded := 0, 0
	warnings := []string{}
	for _, ex := range exchanges {
		fmt.Fprintf(digest, "exchange:%s:%d:%t:%s:%s:%s:%s\n", ex.Answer.RequestID, ex.Ordinal,
			allowed[ex.Answer.RequestID], ex.Question, ex.Answer.Status, ex.Answer.Text, ex.Plan.Mode)
		if !allowed[ex.Answer.RequestID] {
			excluded++
			fmt.Fprintf(&builder, "## Обмен %d\n\n> Обмен исключён: источник исключён правилами или происхождение не установлено.\n\n", ex.Ordinal)
			warnings = append(warnings, fmt.Sprintf("Обмен %d исключён из экспорта.", ex.Ordinal))
			continue
		}
		included++
		model := ex.Plan.Model
		if model == "" {
			model = "не указана"
		}
		fmt.Fprintf(&builder, "## Обмен %d · %s\n\n", ex.Ordinal, exportSafeText(model))
		builder.WriteString("**Вопрос**\n\n")
		builder.WriteString(exportSafeText(ex.Question))
		builder.WriteString("\n\n**Ответ** · ")
		builder.WriteString(exportStatusLabel(ex.Answer.Status))
		if ex.Answer.FinishReason != "" {
			builder.WriteString(" · finish: ")
			builder.WriteString(exportSafeText(ex.Answer.FinishReason))
		}
		if ex.Answer.Code != "" {
			builder.WriteString(" · ")
			builder.WriteString(exportSafeText(ex.Answer.Code))
		}
		if ex.Answer.RetryAfter != "" {
			builder.WriteString(" · Retry-After ")
			builder.WriteString(exportSafeText(ex.Answer.RetryAfter))
		}
		builder.WriteString("\n\n")
		if strings.TrimSpace(ex.Answer.Text) == "" {
			builder.WriteString("_Ответ не содержит текста._\n\n")
		} else {
			builder.WriteString(exportSafeText(ex.Answer.Text))
			builder.WriteString("\n\n")
		}
		if len(ex.Answer.CitedIDs) > 0 {
			builder.WriteString("**Цитаты**\n\n")
			for _, id := range ex.Answer.CitedIDs {
				source, ok := sourceByID(ex.Plan.Sources, id)
				if !ok {
					continue
				}
				fmt.Fprintf(&builder, "- [%s] `%s`, строки %d–%d\n", exportSafeText(id), exportSafeText(source.Path), source.FirstLine, source.LastLine)
			}
			builder.WriteString("\n")
		}
	}
	markdown := strings.TrimRight(builder.String(), "\n") + "\n"
	if len(markdown) > chatExportLimit {
		return chatExportPlan{}, ErrChatExportLimit
	}
	for _, root := range s.options.exportRoots {
		if root != "" {
			fmt.Fprintf(digest, "root:%s\n", strings.ToLower(filepath.Clean(root)))
		}
	}
	digestHex := hex.EncodeToString(digest.Sum(nil))
	return chatExportPlan{id: uuid.NewString(), chatID: chatID, chatVersion: chat.Version, digest: digestHex,
		defaultName: exportDefaultName(title), markdown: markdown, bytes: len(markdown),
		createdAt: time.Now()}, nil
}

func shortProvenanceReason(reason string) string {
	switch {
	case strings.Contains(reason, "приватност"):
		return "правила приватности профиля недоступны"
	case strings.Contains(reason, "циклическ"):
		return "циклическая зависимость контекста"
	case strings.Contains(reason, "отсутств"):
		return "зависимость контекста отсутствует"
	default:
		return reason
	}
}

func (s *Service) PreviewChatExport(chatID string) (ChatExportPreview, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	plan, err := s.buildChatExport(ctx, chatID)
	if err != nil {
		return ChatExportPreview{}, err
	}
	chat, err := s.store.GetChat(ctx, chatID)
	if err != nil {
		return ChatExportPreview{}, err
	}
	exchanges, err := s.store.AllExchanges(ctx, chatID)
	if err != nil {
		return ChatExportPreview{}, err
	}
	// Count excluded exchanges deterministically from the rendered placeholders.
	excluded := strings.Count(plan.markdown, "> Обмен исключён:")
	included := len(exchanges) - excluded
	warnings := []string{}
	if len(exchanges) == 0 {
		warnings = append(warnings, "Чат не содержит обменов.")
	}
	if excluded > 0 {
		// Keep warnings aligned with the exact excluded ordinals.
		for _, ex := range exchanges {
			marker := fmt.Sprintf("## Обмен %d\n\n> Обмен исключён:", ex.Ordinal)
			if strings.Contains(plan.markdown, marker) {
				warnings = append(warnings, fmt.Sprintf("Обмен %d исключён из экспорта.", ex.Ordinal))
			}
		}
	}
	if included == 0 && len(exchanges) > 0 {
		warnings = append(warnings, "В экспорт не вошёл ни один обмен.")
	}
	s.mu.Lock()
	if len(s.exportPlans) >= 16 {
		for id, old := range s.exportPlans {
			if old.used {
				delete(s.exportPlans, id)
				if len(s.exportPlans) < 8 {
					break
				}
			}
		}
	}
	planCopy := plan
	s.exportPlans[plan.id] = &planCopy
	s.mu.Unlock()
	return ChatExportPreview{ExportID: plan.id, ChatID: chatID, Title: chat.Title, DefaultName: plan.defaultName,
		Markdown: plan.markdown, Bytes: plan.bytes, Included: included, Excluded: excluded, Warnings: warnings}, nil
}

func (s *Service) CancelChatExport(exportID string) {
	s.mu.Lock()
	if plan := s.exportPlans[exportID]; plan != nil && !plan.used {
		delete(s.exportPlans, exportID)
	}
	s.mu.Unlock()
}

func (s *Service) ChatExportDefaultName(exportID string) (string, error) {
	if !validUUID(exportID) {
		return "", ErrChatExportStale
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	plan := s.exportPlans[exportID]
	if plan == nil || plan.used || time.Since(plan.createdAt) > 30*time.Minute {
		return "", ErrChatExportStale
	}
	return plan.defaultName, nil
}

func exportOverlapsService(destination string, roots []string) bool {
	cleanedDest := filepath.Clean(destination)
	for _, root := range roots {
		if root == "" {
			continue
		}
		cleanedRoot := filepath.Clean(root)
		if vault.Overlaps(cleanedDest, cleanedRoot) {
			return true
		}
	}
	return false
}

func (s *Service) validateExportDestination(destination string, roots []string) (string, error) {
	if destination == "" || strings.ContainsRune(destination, '\x00') {
		return "", ErrChatExportDestination
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return "", ErrChatExportDestination
	}
	if !strings.EqualFold(filepath.Ext(absolute), ".md") {
		return "", ErrChatExportDestination
	}
	base := filepath.Base(absolute)
	if base == "" || base == "." || base == ".." || len(base) > 255 || strings.ContainsAny(base, `<>:"/\|?*`) ||
		strings.HasSuffix(base, ".") || strings.HasSuffix(base, " ") {
		return "", ErrChatExportDestination
	}
	if exportOverlapsService(absolute, roots) {
		return "", ErrChatExportDestination
	}
	parent := filepath.Dir(absolute)
	if err := s.validateResolvedPath(parent, roots); err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(parent); err == nil {
		parent = resolved
		absolute = filepath.Join(parent, base)
	}
	if exportOverlapsService(absolute, roots) {
		return "", ErrChatExportDestination
	}
	if info, err := os.Lstat(absolute); err == nil {
		_ = info
		return "", ErrChatExportNameTaken
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", ErrChatExportDestination
	}
	return absolute, nil
}

func (s *Service) validateResolvedPath(path string, roots []string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ErrChatExportDestination
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return ErrChatExportDestination
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		resolvedRoot := root
		if real, err := filepath.EvalSymlinks(root); err == nil {
			resolvedRoot = real
		}
		if vault.Overlaps(resolved, resolvedRoot) {
			return ErrChatExportDestination
		}
	}
	return nil
}

func (s *Service) ConfirmChatExport(exportID, destination string) (ChatExportResult, error) {
	if err := s.historyReady(); err != nil {
		return ChatExportResult{}, err
	}
	if !validUUID(exportID) {
		return ChatExportResult{}, ErrChatExportStale
	}
	s.mu.Lock()
	plan := s.exportPlans[exportID]
	if plan == nil || plan.used || time.Since(plan.createdAt) > 30*time.Minute {
		s.mu.Unlock()
		return ChatExportResult{}, ErrChatExportStale
	}
	expected := *plan
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fresh, err := s.buildChatExport(ctx, expected.chatID)
	if err != nil {
		return ChatExportResult{}, err
	}
	if fresh.digest != expected.digest || fresh.chatVersion != expected.chatVersion {
		return ChatExportResult{}, ErrChatExportStale
	}
	if len(fresh.markdown) > chatExportLimit {
		return ChatExportResult{}, ErrChatExportLimit
	}
	if fresh.bytes != expected.bytes {
		return ChatExportResult{}, ErrChatExportStale
	}
	absolute, err := s.validateExportDestination(destination, s.options.exportRoots)
	if err != nil {
		return ChatExportResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return ChatExportResult{}, err
	}
	s.mu.Lock()
	current := s.exportPlans[exportID]
	if current == nil || current.used || time.Since(current.createdAt) > 30*time.Minute {
		s.mu.Unlock()
		return ChatExportResult{}, ErrChatExportStale
	}
	current.used = true
	s.mu.Unlock()
	file, err := os.OpenFile(absolute, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ChatExportResult{}, ErrChatExportNameTaken
		}
		return ChatExportResult{}, ErrChatExportDestination
	}
	created := absolute
	writeErr := func() error {
		if _, err := file.WriteString(fresh.markdown); err != nil {
			return err
		}
		if err := file.Sync(); err != nil {
			return err
		}
		return nil
	}()
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(created)
		if ctx.Err() != nil {
			return ChatExportResult{}, ErrChatExportStale
		}
		return ChatExportResult{}, ErrChatExportDestination
	}
	_ = utf8.ValidString(fresh.markdown)
	return ChatExportResult{Saved: true, Name: filepath.Base(absolute), Bytes: len(fresh.markdown)}, nil
}
