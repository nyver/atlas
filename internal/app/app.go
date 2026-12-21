package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"sync"
	"time"

	"atlas/internal/assistant"
	"atlas/internal/bases"
	"atlas/internal/editorwindow"
	export "atlas/internal/export"
	"atlas/internal/gitversion"
	"atlas/internal/index"
	"atlas/internal/platform"
	"atlas/internal/render"
	"atlas/internal/search"
	"atlas/internal/session"
	"atlas/internal/spell"
	"atlas/internal/vault"
	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

var (
	errClosed         = errors.New("session closed")
	errDialog         = errors.New("dialog unavailable")
	errChanged        = errors.New("indexed result changed")
	errSpellCancelled = errors.New("spell check cancelled")
)

type Dialogs interface {
	ChooseDirectory() (string, error)
	ChooseImage() (string, error)
	ChooseFiles() ([]string, error)
	SaveCopy() (string, error)
	SaveExportFile(format, defaultName string) (string, error)
	ChooseExportDirectory() (string, error)
	Exit()
}

type App struct {
	mu                     sync.Mutex
	dialogMu               sync.Mutex
	ctx                    context.Context
	dialogs                Dialogs
	profiles               session.Profiles
	current                *active
	fts5                   bool
	publish                func(index.Event)
	publishAnswer          func(assistant.Event)
	publishAutoCommit      func(AutoCommitEvent)
	publishHotkey          func(CaptureHotkeyEvent)
	publishAttachment      func(AttachmentScanEvent)
	newHotkeys             func(func()) hotkeyRegistrar
	writeNotesSettings     func(string, vault.NotesSettings) error
	assistantTransport     http.RoundTripper
	forget                 *forgetApproval
	removeProfileSecrets   func(string) error
	configureExport        func(*export.Options)
	startEditorWindow      func(context.Context, string, editorwindow.Hello) (editorWindowProcess, error)
	publishEditorWindow    func(EditorWindowEvent)
	version, sqliteVersion string
}

type active struct {
	id                    string
	ctx                   context.Context
	cancel                context.CancelFunc
	vault                 *vault.Workspace
	index                 *index.Service
	refactorPlans         map[string]*refactorPlanEntry
	overviewReads         map[string]context.CancelFunc
	renders               *render.Queue
	previews              *render.Cache
	git                   *gitversion.Repository
	gitTask               *gitTask
	autoCommits           map[string]*autoCommitAttempt
	autoBatch             *autoCommitBatch
	autoCommitBatchWindow time.Duration
	autoQueue             []autoCommitRequest
	publishAutoCommit     func(AutoCommitEvent)
	noteEffects           map[string]bool
	picked                map[string]pickedAttachment
	hotkey                hotkeyRegistrar
	hotkeyStatus          HotkeyStatus
	hotkeyStopped         bool
	captureMu             sync.Mutex
	captureSeq            uint64
	capturePendingSeq     uint64
	publishHotkey         func(CaptureHotkeyEvent)
	gitUnsafe             bool
	assistant             *assistant.Service
	log                   *diagnosticLog
	report                DiagnosticReport
	attachmentMu          sync.Mutex
	attachmentScan        *attachmentScanTask
	publishAttachmentScan func(AttachmentScanEvent)
	exports               *export.Service
	basesOps              map[string]basesOperation
	editorMu              sync.Mutex
	editorWindows         map[string]*editorWindowEntry
	publishEditorWindow   func(EditorWindowEvent)
	spell                 *spell.Service
}

func SetIndexPublisher(a *App, publish func(index.Event)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.publish = publish
}

func SetAutoCommitPublisher(a *App, publish func(AutoCommitEvent)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.publishAutoCommit = publish
}

func SetAttachmentScanPublisher(a *App, publish func(AttachmentScanEvent)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.publishAttachment = publish
}

func SetEditorWindowPublisher(a *App, publish func(EditorWindowEvent)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.publishEditorWindow = publish
}

func Shutdown(a *App) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != nil {
		a.current.stop()
		a.current = nil
	}
}

func (s *active) stop() {
	s.editorMu.Lock()
	windows := make([]*editorWindowEntry, 0, len(s.editorWindows))
	for id, entry := range s.editorWindows {
		windows = append(windows, entry)
		delete(s.editorWindows, id)
	}
	s.editorMu.Unlock()
	for _, entry := range windows {
		entry.process.Stop()
	}
	if s.exports != nil {
		s.exports.Close()
	}
	s.captureMu.Lock()
	s.hotkeyStopped = true
	s.capturePendingSeq = 0
	registrar := s.hotkey
	s.hotkey = nil
	s.captureMu.Unlock()
	if registrar != nil {
		registrar.Close()
	}
	for id, entry := range s.refactorPlans {
		entry.cancel()
		delete(s.refactorPlans, id)
	}
	if s.autoBatch != nil {
		if s.autoBatch.timer != nil {
			s.autoBatch.timer.Stop()
		}
		s.autoBatch = nil
	}
	s.attachmentMu.Lock()
	scan := s.attachmentScan
	s.attachmentMu.Unlock()
	if scan != nil {
		scan.cancel()
		<-scan.done
	}
	s.cancel()
	s.assistant.Close()
	if s.gitTask != nil {
		<-s.gitTask.done
	}
	s.renders.Close()
	if s.index != nil {
		s.index.Close()
	}
}

func New(ctx context.Context, home string, dialogs Dialogs, fts5 bool) *App {
	return &App{ctx: ctx, profiles: session.Profiles{Home: home}, dialogs: dialogs, fts5: fts5,
		newHotkeys:           func(onPress func()) hotkeyRegistrar { return platform.StartHotkey(onPress) },
		writeNotesSettings:   vault.WriteNotesSettings,
		removeProfileSecrets: func(id string) error { return assistant.NewProfiles("", id).ForgetSecrets() },
		startEditorWindow: func(ctx context.Context, exe string, hello editorwindow.Hello) (editorWindowProcess, error) {
			return editorwindow.Start(ctx, exe, hello)
		}}
}

type Failure struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type Result[T any] struct {
	OK    bool     `json:"ok"`
	Value *T       `json:"value,omitempty"`
	Error *Failure `json:"error,omitempty"`
}

func result[T any](value T, err error) Result[T] {
	if err != nil {
		failure := failureFor(err)
		return Result[T]{Error: &failure}
	}
	return Result[T]{OK: true, Value: &value}
}

func failureFor(err error) Failure {
	if failure := answerFailure(err); failure != nil {
		return *failure
	}
	var syntax search.SyntaxError
	switch {
	case errors.Is(err, gitversion.ErrUnavailable):
		return Failure{"GIT_UNAVAILABLE", "Git for Windows не найден.", false}
	case errors.Is(err, gitversion.ErrUntrusted):
		return Failure{"GIT_UNTRUSTED", "Подтвердите доверие к репозиторию.", false}
	case errors.Is(err, gitversion.ErrConfig):
		return Failure{"GIT_CONFIG", "Локальные настройки Git повреждены или имеют неизвестную версию.", false}
	case errors.Is(err, gitversion.ErrTemplateSyntax):
		return Failure{"GIT_TEMPLATE_SYNTAX", "Проверьте имена макросов и фигурные скобки в шаблоне сообщения.", false}
	case errors.Is(err, gitversion.ErrTemplateEmpty):
		return Failure{"GIT_TEMPLATE_EMPTY", "Введите непустое сообщение коммита.", false}
	case errors.Is(err, gitversion.ErrTemplateSize):
		return Failure{"GIT_TEMPLATE_SIZE", "Шаблон и итоговое сообщение должны занимать до 16 КиБ.", false}
	case errors.Is(err, gitversion.ErrAutoCommitIgnored):
		return Failure{"GIT_IGNORED", "Файл исключён правилами Git.", false}
	case errors.Is(err, gitversion.ErrAutoCommitNoChanges):
		return Failure{"GIT_NO_CHANGES", "В Git нет изменений для коммита.", false}
	case errors.Is(err, gitversion.ErrAutoCommitCheckState):
		return Failure{"GIT_CHECK_STATE", "Обновите статус Git перед следующим автокоммитом.", true}
	case errors.Is(err, gitversion.ErrNested):
		return Failure{"GIT_NESTED", "Выберите корневую папку рабочего дерева Git.", false}
	case errors.Is(err, gitversion.ErrStale):
		return Failure{"GIT_PLAN_STALE", "Состояние Git изменилось. Обновите статус и проверьте изменения.", true}
	case errors.Is(err, gitversion.ErrStaged):
		return Failure{"GIT_STAGED", "В индексе Git остались подготовленные изменения. Проверьте раздел «Подготовлено».", false}
	case errors.Is(err, gitversion.ErrDirty):
		return Failure{"GIT_DIRTY", "Рабочая папка, открытые вкладки или операция Git требуют проверки.", false}
	case errors.Is(err, gitversion.ErrDiverged):
		return Failure{"GIT_DIVERGED", "Ветки разошлись или удалённая ветка опережает локальную. Обе версии сохранены.", false}
	case errors.Is(err, gitversion.ErrMergeBlocked):
		return Failure{"GIT_MERGE_BLOCKED", "План слияния заблокирован: обнаружен неподдерживаемый или неоднозначный случай. Частичное применение недоступно.", false}
	case errors.Is(err, gitversion.ErrMergeUnresolved):
		return Failure{"GIT_MERGE_UNRESOLVED", "Выберите сторону для каждого конфликтного блока перед подтверждением слияния.", false}
	case errors.Is(err, gitversion.ErrBackup):
		return Failure{"GIT_MERGE_BACKUP", "Не удалось сохранить проверяемые копии вытесняемых версий. Слияние не начато.", true}
	case errors.Is(err, gitversion.ErrMergeRecovery):
		return Failure{"GIT_MERGE_RECOVERY", "Предыдущее слияние не завершено. Сверьте состояние и продолжите или отмените его.", true}
	case errors.Is(err, gitversion.ErrMergeUnsafe):
		return Failure{"GIT_MERGE_UNSAFE", "Состояние слияния не подтверждено. Файлы сохранены, запись приостановлена до сверки.", false}
	case errors.Is(err, gitversion.ErrUpstream):
		return Failure{"GIT_UPSTREAM", "Для ветки требуется доступная отслеживаемая ветка и один адрес remote.", false}
	case errors.Is(err, gitversion.ErrRemote):
		return Failure{"GIT_REMOTE_DISABLED", "Синхронизация Git выключена для этой базы.", false}
	case errors.Is(err, gitversion.ErrDetached):
		return Failure{"GIT_DETACHED", "HEAD указывает на коммит. Выберите ветку во внешнем Git.", false}
	case errors.Is(err, gitversion.ErrAuth):
		return Failure{"GIT_AUTH", "Git отклонил учётные данные или доступ к репозиторию.", false}
	case errors.Is(err, gitversion.ErrNetwork):
		return Failure{"GIT_NETWORK", "Соединение с remote прервалось. Проверьте состояние через Fetch.", true}
	case errors.Is(err, gitversion.ErrUncertain):
		return Failure{"GIT_UNCERTAIN", "Git не подтвердил итог операции. Сверьте HEAD и подготовленные пути. Для push используйте Fetch.", false}
	case errors.Is(err, gitversion.ErrTimeout):
		return Failure{"GIT_TIMEOUT", "Git не завершился за отведённое время. Проверьте статус.", true}
	case errors.Is(err, gitversion.ErrBusy):
		return Failure{"GIT_BUSY", "Завершите или отмените текущую операцию Git.", true}
	case errors.Is(err, gitversion.ErrRejected):
		return Failure{"GIT_REJECTED", "Git отклонил команду. Проверьте состояние, настройки пользователя и hooks.", false}
	case errors.Is(err, gitversion.ErrRepository):
		return Failure{"GIT_REPOSITORY", "Рабочее дерево Git недоступно.", false}
	case errors.Is(err, vault.ErrPrivacy):
		return Failure{"PRIVACY_DAMAGED", "Настройки приватных папок повреждены или имеют неизвестную версию. Явно сбросьте список, чтобы продолжить.", false}
	case errors.Is(err, vault.ErrPrivacyReview):
		return Failure{"PRIVACY_REVIEW_REQUIRED", "Приватная папка отсутствует, перемещена или заменена. Пересмотрите исключения в профиле.", false}
	case errors.Is(err, vault.ErrPrivacyRevision):
		return Failure{"PRIVACY_STALE", "Список приватных папок изменился. Обновите его и повторите действие.", true}
	case errors.Is(err, export.ErrPlanUnavailable):
		return Failure{"EXPORT_PLAN_UNAVAILABLE", "План экспорта устарел или недоступен. Подготовьте состав заново.", true}
	case errors.Is(err, export.ErrPlanStale):
		return Failure{"EXPORT_PLAN_STALE", "Состав, источники или настройки изменились. Подготовьте новый просмотр.", true}
	case errors.Is(err, export.ErrIssuesPending):
		return Failure{"EXPORT_ISSUES_PENDING", "Подтвердите пропуски или повторите подготовку проблемных иллюстраций.", false}
	case errors.Is(err, export.ErrScanIncomplete):
		return Failure{"EXPORT_SCAN_INCOMPLETE", "Не удалось проверить часть выбранного дерева. Проверьте доступ и повторите.", true}
	case errors.Is(err, export.ErrEmptySelection):
		return Failure{"EXPORT_EMPTY_SELECTION", "В выбранном составе не осталось страниц после применения исключений.", false}
	case errors.Is(err, export.ErrDestinationChanged):
		return Failure{"EXPORT_DESTINATION_CHANGED", "Папка назначения изменилась или недоступна. Выберите место заново.", true}
	case errors.Is(err, export.ErrUncertainPublish):
		return Failure{"EXPORT_UNCERTAIN", "Результат записи не подтверждён. Проверьте итоговый путь перед повтором.", false}
	case errors.Is(err, export.ErrPrivateTarget):
		return Failure{"EXPORT_PRIVATE_TARGET", "Заметка находится в приватной папке и исключена из экспорта.", false}
	case errors.Is(err, export.ErrPrintUnavailable), errors.Is(err, render.ErrExportPrint):
		return Failure{"PRINT_UNAVAILABLE", "Системный диалог печати недоступен в этой среде. Автономный HTML остаётся доступен.", false}
	case errors.Is(err, export.ErrPDFUnavailable):
		return Failure{"PDF_UNAVAILABLE", "Создание PDF недоступно в этой среде. Автономный HTML остаётся доступен.", false}
	case errors.Is(err, export.ErrLimit):
		return Failure{"EXPORT_LIMIT", "Превышен допустимый размер или лимит экспорта.", false}
	case errors.Is(err, export.ErrCancelled):
		return Failure{"EXPORT_CANCELLED", "Операция экспорта отменена.", true}
	case errors.Is(err, export.ErrBusy):
		return Failure{"EXPORT_BUSY", "Дождитесь завершения текущей операции экспорта.", true}
	case errors.Is(err, export.ErrSiteIntegrity):
		return Failure{"EXPORT_SITE_BROKEN", "Внутренние ссылки сайта не прошли проверку. Повторите подготовку.", true}
	case errors.Is(err, render.ErrTimeout):
		return Failure{"RENDER_TIMEOUT", "Не удалось построить схему за отведённое время.", true}
	case errors.Is(err, render.ErrPassword):
		return Failure{"PDF_PASSWORD", "PDF защищён паролем. Снимите защиту или откройте другой документ.", false}
	case errors.Is(err, render.ErrFormat):
		return Failure{"PDF_FORMAT", "Не удалось прочитать PDF: файл повреждён или не является PDF.", false}
	case errors.Is(err, render.ErrPage):
		return Failure{"PDF_PAGE", "Указанная страница отсутствует в документе.", false}
	case errors.Is(err, render.ErrCancelled):
		return Failure{"RENDER_CANCELLED", "Показ отменён.", true}
	case errors.Is(err, render.ErrBusy):
		return Failure{"RENDER_BUSY", "Очередь предпросмотра занята. Повторите показ.", true}
	case errors.Is(err, render.ErrJava):
		return Failure{"JAVA_UNAVAILABLE", "Выберите доступную Java в настройках рендереров.", false}
	case errors.Is(err, render.ErrJAR):
		return Failure{"PLANTUML_UNAVAILABLE", "Выберите и проверьте доверенный PlantUML JAR в настройках.", false}
	case errors.Is(err, render.ErrGraphviz):
		return Failure{"GRAPHVIZ_UNAVAILABLE", "Для этой схемы требуется Graphviz. Проверьте путь к dot.exe в настройках.", false}
	case errors.Is(err, render.ErrToolPath):
		return Failure{"RENDER_TOOL_PATH", "Выберите локальный файл инструмента вне рабочей папки.", false}
	case errors.Is(err, render.ErrConfig):
		return Failure{"RENDER_CONFIG", "Версия настроек рендереров недоступна.", false}
	case errors.Is(err, render.ErrBundle):
		return Failure{"RENDER_BUNDLE", "Встроенный комплект PlantUML отсутствует или повреждён. Переустановите проверенный пакет Атласа или выберите внешние инструменты.", false}
	case errors.Is(err, render.ErrLimit):
		return Failure{"LIMIT", "Превышен допустимый размер или лимит предпросмотра.", false}
	case errors.Is(err, render.ErrSyntax):
		return Failure{"RENDER_SYNTAX", "Проверьте синтаксис схемы.", false}
	case errors.Is(err, render.ErrSVG):
		return Failure{"UNSUPPORTED_SVG", "Безопасное превью этого SVG недоступно.", false}
	case errors.Is(err, render.ErrEngine):
		return Failure{"RENDER_UNAVAILABLE", "Локальный предпросмотр недоступен. Повторите показ.", true}
	case errors.As(err, &syntax):
		return Failure{"INVALID_QUERY", fmt.Sprintf("Закройте кавычку в позиции %d.", syntax.Position), false}
	case errors.Is(err, search.ErrQuery):
		return Failure{"INVALID_QUERY", "Проверьте запрос. Допустимо до 512 символов и 24 условий.", false}
	case errors.As(err, new(*bases.Error)):
		var basesErr *bases.Error
		if errors.As(err, &basesErr) {
			return Failure{basesErr.Code, basesErr.Error(), false}
		}
		return Failure{"BASES_SYNTAX", "Проверьте запрос Atlas Bases.", false}
	case errors.Is(err, index.ErrUpgrade):
		return Failure{"INDEX_UPGRADING", "Индекс Atlas Bases ещё обновляется. Повторите запрос после завершения.", true}
	case errors.Is(err, index.ErrCursor):
		return Failure{"CURSOR_STALE", "Индекс изменился. Обновите результаты.", true}
	case errors.Is(err, index.ErrBusy), errors.Is(err, context.DeadlineExceeded):
		return Failure{"INDEX_BUSY", "Индекс обновляется. Повторите запрос.", true}
	case errors.Is(err, index.ErrDisabled):
		return Failure{"INDEX_UNAVAILABLE", "Локальный индекс пока недоступен.", true}
	case errors.Is(err, index.ErrCorrupt):
		return Failure{"INDEX_CORRUPT", "Требуется перестройка индекса.", true}
	case errors.Is(err, index.ErrSchema):
		return Failure{"INDEX_SCHEMA", "Индекс создан более новой версией приложения.", false}
	case errors.Is(err, editorwindow.ErrForeignID), errors.Is(err, editorwindow.ErrBadProtocol):
		return Failure{"EDITOR_WINDOW_INVALID", "Команда относится к другому окну редактора.", false}
	case errors.Is(err, editorwindow.ErrQueueFull):
		return Failure{"EDITOR_WINDOW_BUSY", "Окно редактора не успевает обработать сообщения. Повторите действие.", true}
	case errors.Is(err, editorwindow.ErrClosed):
		return Failure{"EDITOR_WINDOW_CLOSED", "Окно редактора закрыто.", true}
	case errors.Is(err, editorwindow.ErrLimit):
		return Failure{"LIMIT", "Превышен допустимый размер сообщения окна редактора.", false}
	case errors.Is(err, errChanged):
		return Failure{"SOURCE_CHANGED", "Файл изменился. Обновите выдачу или откройте ссылку повторно.", true}
	case errors.Is(err, errClosed), errors.Is(err, context.Canceled):
		return Failure{"SESSION_CLOSED", "Каталог уже закрыт.", false}
	case errors.Is(err, errDialog):
		return Failure{"DIALOG_UNAVAILABLE", "Не удалось открыть системный диалог.", true}
	case errors.Is(err, session.ErrRebind):
		return Failure{"ROOT_CHANGED", "По этому пути находится другой каталог. Выберите папку заново и подтвердите привязку.", false}
	case errors.Is(err, errForgetOpen):
		return Failure{"PROFILE_OPEN", "Закройте базу перед очисткой профиля.", true}
	case errors.Is(err, session.ErrForgetPending):
		return Failure{"FORGET_PENDING", "Завершите очистку профиля из списка недавних баз.", true}
	case errors.Is(err, session.ErrForgetStale):
		return Failure{"FORGET_STALE", "Состояние профиля изменилось. Проверьте остатки и подтвердите заново.", true}
	case errors.Is(err, vault.ErrNavigation):
		return Failure{"PROFILE_NAVIGATION", "Настройки поиска и избранного повреждены или имеют неизвестную версию.", false}
	case errors.Is(err, vault.ErrNavigationName):
		return Failure{"INVALID_SEARCH_NAME", "Укажите непустое имя сохранённого поиска до 200 символов.", false}
	case errors.Is(err, vault.ErrNavigationTaken):
		return Failure{"SEARCH_NAME_TAKEN", "Поиск с таким именем уже сохранён.", false}
	case errors.Is(err, vault.ErrNavigationMissing):
		return Failure{"SEARCH_NOT_FOUND", "Сохранённый поиск не найден. Обновите список.", true}
	case errors.Is(err, errSpellCancelled):
		return Failure{"SPELL_CANCELLED", "Проверка орфографии устарела. Достаточно проверки нового текста.", true}
	case errors.Is(err, spell.ErrDictionary):
		return Failure{"SPELL_UNAVAILABLE", "Локальный словарь недоступен. Проверка орфографии отключена; ввод и сохранение продолжают работать.", false}
	case errors.Is(err, spell.ErrLanguage):
		return Failure{"SPELL_LANGUAGE", "Язык проверки орфографии не поддерживается.", false}
	case errors.Is(err, vault.ErrDictionaryProfile):
		return Failure{"DICTIONARY_DAMAGED", "Словарь профиля повреждён или имеет неизвестную версию. Проверка орфографии не использует его.", false}
	case errors.Is(err, vault.ErrDictionaryWord):
		return Failure{"DICTIONARY_WORD", "Укажите одно слово из букв, дефиса или апострофа длиной до 100 символов.", false}
	case errors.Is(err, vault.ErrDictionaryMissing):
		return Failure{"DICTIONARY_MISSING", "Слово отсутствует в словаре профиля. Обновите список.", true}
	case errors.Is(err, vault.ErrDictionaryStale):
		return Failure{"DICTIONARY_STALE", "Словарь профиля изменился. Обновите список и повторите.", true}
	case errors.Is(err, vault.ErrHistoryDamaged):
		return Failure{"HISTORY_DAMAGED", "Локальная история профиля повреждена или имеет неизвестную версию. Файлы заметок не затронуты; доступна очистка истории.", false}
	case errors.Is(err, vault.ErrHistorySnapshot):
		return Failure{"HISTORY_SNAPSHOT", "Выбранный снимок отсутствует или повреждён. Выберите другую версию.", true}
	case errors.Is(err, vault.ErrHistoryStale):
		return Failure{"HISTORY_STALE", "Текст или файл изменились после сравнения. Обновите сравнение и повторите восстановление.", true}
	case errors.Is(err, vault.ErrHistoryProfile):
		return Failure{"HISTORY_PROFILE", "Профиль истории недоступен. Повторите после проверки расположения профиля.", true}
	case errors.Is(err, vault.ErrBookmark):
		return Failure{"BOOKMARK_INVALID", "Закладка недоступна: укажите строку или заголовок существующей заметки.", false}
	case errors.Is(err, vault.ErrBookmarkStale):
		return Failure{"BOOKMARK_STALE", "Список закладок изменился. Обновите список и повторите.", true}
	case errors.Is(err, vault.ErrBookmarkMissing):
		return Failure{"BOOKMARK_MISSING", "Закладка не найдена. Обновите список.", true}
	case errors.Is(err, vault.ErrWorkspaceName):
		return Failure{"WORKSPACE_NAME", "Укажите непустое имя пространства до 80 символов.", false}
	case errors.Is(err, vault.ErrWorkspaceTaken):
		return Failure{"WORKSPACE_EXISTS", "Пространство с таким именем уже сохранено.", false}
	case errors.Is(err, vault.ErrWorkspaceStale):
		return Failure{"WORKSPACE_STALE", "Пространство изменилось. Обновите список и повторите действие.", true}
	case errors.Is(err, vault.ErrWorkspaceAbsent):
		return Failure{"WORKSPACE_MISSING", "Сохранённое пространство не найдено. Обновите список.", true}
	case errors.Is(err, vault.ErrConfig):
		return Failure{"PROFILE_CONFIG", "Настройки профиля повреждены или имеют неизвестную версию.", false}
	case errors.Is(err, vault.ErrDailyMask):
		return Failure{"INVALID_DAILY_MASK", "Маска должна содержать YYYY, MM, DD, разделитель / и имя файла .md внутри базы.", false}
	case errors.Is(err, vault.ErrDailyTemplate):
		return Failure{"INVALID_TEMPLATE_NAME", "Укажите имя файла шаблона .md в папке Templates/.", false}
	case errors.Is(err, vault.ErrCaptureDestination):
		return Failure{"INVALID_DESTINATION", "Выберите назначение Inbox или «Сегодня».", false}
	case errors.Is(err, vault.ErrAttachmentSettings):
		return Failure{"INVALID_ATTACHMENT_SETTINGS", "Папка и шаблон вложения недопустимы. Укажите относительную папку и допустимый шаблон имени.", false}
	case errors.Is(err, vault.ErrHotkey), errors.Is(err, platform.ErrHotkeyInvalid):
		return Failure{"INVALID_HOTKEY", "Укажите сочетание с модификатором и клавишей A–Z, 0–9 или F1–F24.", false}
	case errors.Is(err, platform.ErrHotkeyConflict):
		return Failure{"HOTKEY_CONFLICT", "Не удалось зарегистрировать сочетание: оно занято другим приложением или недоступно Windows. Назначьте другое сочетание или отключите его.", false}
	case errors.Is(err, platform.ErrHotkeyClosed):
		return Failure{"HOTKEY_UNAVAILABLE", "Обработчик глобального сочетания недоступен.", true}
	case errors.Is(err, vault.ErrTemplateSyntax):
		message := "Проверьте синтаксис шаблона."
		if templateErr := vault.TemplateErrorOf(err); templateErr != nil {
			message = "Ошибка шаблона: " + templateErr.Error() + "."
		}
		return Failure{"TEMPLATE_SYNTAX", message, false}
	case errors.Is(err, vault.ErrTemplateChanged):
		return Failure{"TEMPLATE_CHANGED", "Шаблон изменился. Обновите выбор и подтвердите создание.", true}
	case errors.Is(err, vault.ErrTemplateManual):
		return Failure{"TEMPLATE_MANUAL", "Для автоматического создания доступны только {{date}}, {{name}} и {{folder}}. Шаблон с {{selection}} или {{yaml.KEY}} применяйте через «Создать по шаблону».", false}
	case errors.Is(err, vault.ErrTemplate):
		return Failure{"TEMPLATE_UNAVAILABLE", "Шаблон не найден или недоступен.", false}
	case errors.Is(err, session.ErrProfiles):
		return Failure{"PROFILES_DAMAGED", "Список профилей повреждён. Папку можно выбрать заново.", false}
	case errors.Is(err, session.ErrManaged), errors.Is(err, platform.ErrBoundary), errors.Is(err, windows.ERROR_CANT_ACCESS_FILE):
		return Failure{"OUTSIDE_VAULT", "Путь недоступен в текущей базе.", false}
	case errors.Is(err, vault.ErrStaleNode), errors.Is(err, fs.ErrNotExist), errors.Is(err, windows.ERROR_DIRECTORY):
		return Failure{"FILE_MISSING", "Файл или папка больше недоступны.", true}
	case errors.Is(err, vault.ErrReadOnly), errors.Is(err, fs.ErrPermission), errors.Is(err, windows.ERROR_WRITE_PROTECT):
		return Failure{"READ_ONLY", "Доступ на запись запрещён. Текст можно сохранить копией.", false}
	case errors.Is(err, fs.ErrExist):
		return Failure{"NAME_TAKEN", "Это имя уже занято.", false}
	case errors.Is(err, vault.ErrName):
		return Failure{"INVALID_NAME", "Укажите допустимое имя файла или папки.", false}
	case errors.Is(err, vault.ErrCursor):
		return Failure{"CURSOR_STALE", "Состав папки изменился. Обновите список.", true}
	case errors.Is(err, vault.ErrBusy):
		return Failure{"NODE_BUSY", "Сохраните или отмените несохранённые правки в затронутых файлах и повторите.", false}
	case errors.Is(err, vault.ErrDeletePlan):
		return Failure{"DELETE_PLAN_UNAVAILABLE", "Состав объекта или найденные ссылки изменились. Просмотрите удаление заново.", true}
	case errors.Is(err, vault.ErrDeleteRisk):
		return Failure{"DELETE_RISK_REQUIRED", "Подтвердите удаление объекта со ссылками или неполной проверкой.", false}
	case errors.Is(err, vault.ErrTarget):
		return Failure{"TARGET_CONFLICT", "Имя занято, либо целевая папка находится внутри перемещаемой.", false}
	case errors.Is(err, vault.ErrTargetLimit):
		return Failure{"TARGET_LIMIT", "В папке слишком много объектов для этой операции. Удалите её внешними средствами.", false}
	case errors.Is(err, vault.ErrRecycle):
		return Failure{"RECYCLE_UNAVAILABLE", "Не удалось поместить объект в корзину. Проверьте доступность корзины или выберите безвозвратное удаление.", false}
	case errors.Is(err, vault.ErrUndoEmpty):
		return Failure{"NOTHING_TO_UNDO", "Отменять нечего.", false}
	case errors.Is(err, vault.ErrUndoUnavailable):
		return Failure{"UNDO_UNAVAILABLE", "Не удалось отменить операцию: объект изменился или больше недоступен.", false}
	case errors.Is(err, vault.ErrExceeded):
		return Failure{"LIMIT", "Превышен допустимый размер или лимит операции.", false}
	case errors.Is(err, vault.ErrUnsupported):
		return Failure{"UNSUPPORTED", "Формат файла недоступен для этого действия.", false}
	case errors.Is(err, vault.ErrConflict):
		return Failure{"REVISION_CONFLICT", "Файл изменился с момента открытия.", true}
	case errors.Is(err, vault.ErrNormalize):
		return Failure{"NORMALIZATION_REQUIRED", "Выберите окончания строк LF или CRLF.", false}
	case errors.Is(err, vault.ErrUncertain):
		return Failure{"SAVE_UNCERTAIN", "Откройте восстановление и сравните сохранённые версии.", false}
	case errors.Is(err, vault.ErrPattern):
		return Failure{"INVALID_PATTERN", "Проверьте выражение регулярного поиска.", false}
	case errors.Is(err, vault.ErrProperty):
		return Failure{"INVALID_PROPERTY", "Проверьте имя и значение свойства.", false}
	case errors.Is(err, vault.ErrLinkTarget):
		return Failure{"INVALID_LINK_TARGET", "Укажите допустимую новую цель ссылки.", false}
	case errors.Is(err, vault.ErrSelection):
		return Failure{"SELECTION_INVALID", "Выберите один непустой диапазон текста для извлечения.", false}
	case errors.Is(err, vault.ErrYAML):
		return Failure{"YAML_SELECTION", "Нельзя извлечь или разорвать YAML-свойства заметки.", false}
	case errors.Is(err, vault.ErrRefactorBusy):
		return Failure{"REFACTOR_BUSY", "Дождитесь завершения текущего рефакторинга.", true}
	case errors.Is(err, vault.ErrRefactorPlan):
		return Failure{"REFACTOR_PLAN_UNAVAILABLE", "План рефакторинга устарел или недоступен. Постройте его заново.", true}
	case errors.Is(err, vault.ErrRefactorFailed):
		return Failure{"REFACTOR_FAILED", "Операция рефакторинга не завершена. Проверьте файлы и повторите.", true}
	case errors.Is(err, vault.ErrOperation):
		return Failure{"INVALID_OPERATION", "Параметры операции недействительны.", false}
	default:
		return Failure{"IO_ERROR", "Операция с файлом не завершилась. Можно повторить после проверки.", true}
	}
}

type ChooseRequest struct {
	Rebind        bool `json:"rebind"`
	ResetProfiles bool `json:"resetProfiles"`
}

type RecentRequest struct {
	VaultID string `json:"vaultId"`
}

type SessionRef struct {
	SessionID string `json:"sessionId"`
}

type SessionInfo struct {
	SessionID     string       `json:"sessionId"`
	VaultID       string       `json:"vaultId"`
	Name          string       `json:"name"`
	RootID        string       `json:"rootId"`
	InitialFileID string       `json:"initialFileId"`
	FTS5          bool         `json:"fts5"`
	Layout        vault.Layout `json:"layout"`
}

type OpenResponse struct {
	Cancelled bool         `json:"cancelled"`
	Session   *SessionInfo `json:"session,omitempty"`
}

type Done struct {
	Cancelled bool `json:"cancelled"`
}

func (a *App) RecentProfiles() Result[[]session.Recent] {
	a.mu.Lock()
	defer a.mu.Unlock()
	profiles, err := a.profiles.Recent()
	return result(profiles, err)
}

func (a *App) ChooseVault(req ChooseRequest) Result[OpenResponse] {
	a.dialogMu.Lock()
	defer a.dialogMu.Unlock()
	root, err := a.dialogs.ChooseDirectory()
	if err != nil {
		return result(OpenResponse{}, errDialog)
	}
	if root == "" {
		return result(OpenResponse{Cancelled: true}, nil)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	w, recent, err := a.profiles.Choose(root, req.Rebind, req.ResetProfiles)
	return a.activate(w, recent, err)
}

func (a *App) OpenRecent(req RecentRequest) Result[OpenResponse] {
	a.mu.Lock()
	defer a.mu.Unlock()
	w, recent, err := a.profiles.OpenRecent(req.VaultID)
	return a.activate(w, recent, err)
}

func (a *App) activate(w *vault.Workspace, profile session.Recent, err error) Result[OpenResponse] {
	if err != nil {
		return result(OpenResponse{}, err)
	}
	if a.forget != nil && a.forget.plan.Preview.VaultID == w.VaultID {
		a.forget = nil
	}
	ctx, cancel := context.WithCancel(a.ctx)
	if _, err := w.CollectRecovery(); err != nil {
		cancel()
		return result(OpenResponse{}, err)
	}
	if a.current != nil {
		a.current.stop()
	}
	a.current = &active{id: uuid.NewString(), ctx: ctx, cancel: cancel, vault: w, picked: make(map[string]pickedAttachment),
		git: gitversion.New(w, rasterizeGitSVG), renders: render.NewQueue(ctx), previews: render.NewCache(w.DataDir),
		publishAutoCommit: a.publishAutoCommit, publishAttachmentScan: a.publishAttachment,
		publishEditorWindow: a.publishEditorWindow, autoCommitBatchWindow: autoCommitBatchWindow}
	exportOptions := export.Options{Root: w.RootPath, RootIdentity: w.RootIdentity, ProfileDir: w.DataDir,
		Renderer: export.NewDefaultRenderer(w.RootPath, w.DataDir), ToPDF: defaultExportPDF, ShowPrint: defaultExportPrint}
	if a.configureExport != nil {
		a.configureExport(&exportOptions)
	}
	a.current.exports = export.NewService(ctx, exportOptions)
	spellService, _ := spell.NewService(ctx)
	a.current.spell = spellService
	a.startHotkey(a.current)
	log := &diagnosticLog{profile: w.DataDir, limit: 5 << 20}
	a.current.log = log
	layout := w.ReadLayout()
	initial := layout.ActiveID
	if initial == "" {
		initial = w.InitialNote(ctx)
	}
	if a.fts5 {
		publish := a.publish
		session := a.current
		a.current.index = index.Start(ctx, a.current.id, w.DataDir, w.IndexSource(), func(event index.Event) {
			if event.Topic == "index.ready" || event.Topic == "job.failed" {
				_ = log.write(indexModule, indexOutcome(event.Data), 0, 0, event.Data.Scanned)
				a.invalidateAttachmentFor(session)
			}
			if publish != nil {
				publish(event)
			}
		})
	}
	if svc := a.current.index; svc != nil {
		w.Incoming = func(relative string) ([]vault.IncomingLink, error) {
			return svc.IncomingForRewrite(ctx, relative)
		}
		w.RefactorIndex = svc
	}
	publishAnswer := a.publishAnswer
	a.current.assistant = newAssistant(a.current, func(event assistant.Event) {
		if event.Topic == "answer.done" {
			outcome := diagnosticOK
			switch event.Data.Status {
			case "complete":
			case "cancelled":
				outcome = diagnosticCancelled
			default:
				outcome = diagnosticFailed
			}
			_ = log.write(assistantModule, outcome, 0, 0, 0)
		}
		if publishAnswer != nil {
			publishAnswer(event)
		}
	}, a.assistantTransport)
	if err := a.current.assistant.ReconcileEditOperations(); err != nil {
		_ = log.write(assistantModule, diagnosticFailed, 0, 0, 0)
	}
	return result(OpenResponse{Session: &SessionInfo{
		SessionID: a.current.id, VaultID: profile.VaultID, Name: profile.Name, RootID: w.RootID,
		InitialFileID: initial, FTS5: a.fts5, Layout: layout,
	}}, nil)
}

func within[T any](a *App, ref SessionRef, run func(*active) (T, error)) Result[T] {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current == nil || a.current.id != ref.SessionID || a.current.ctx.Err() != nil {
		var empty T
		return result(empty, errClosed)
	}
	value, err := run(a.current)
	return result(value, err)
}

func (a *App) CloseVault(ref SessionRef) Result[Done] {
	return within(a, ref, func(current *active) (Done, error) {
		current.stop()
		a.current = nil
		return Done{}, nil
	})
}

func (a *App) Quit() Result[Done] {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != nil {
		return result(Done{}, vault.ErrOperation)
	}
	a.dialogs.Exit()
	return result(Done{}, nil)
}

type ListRequest struct {
	SessionRef
	DirID  string `json:"dirId"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

type FileRequest struct {
	SessionRef
	FileID string `json:"fileId"`
}

type LinkRequest struct {
	SessionRef
	FromID string `json:"fromId"`
	Target string `json:"target"`
}

type CreateRequest struct {
	SessionRef
	vault.CreateInput
}

type SaveRequest struct {
	SessionRef
	vault.SaveInput
	Auto bool `json:"auto,omitempty"`
}

type OperationRequest struct {
	SessionRef
	OperationID string `json:"operationId"`
}

type PutDraftRequest struct {
	SessionRef
	vault.DraftInput
}

type ResolveDraftRequest struct {
	SessionRef
	DraftID  string `json:"draftId"`
	Checksum string `json:"checksum"`
}

type DiscardRequest struct {
	FileRequest
	EditSeq int `json:"editSeq"`
}

type LayoutRequest struct {
	SessionRef
	Layout vault.Layout `json:"layout"`
}

func (a *App) SaveLayout(req LayoutRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) { return Done{}, s.vault.WriteLayout(req.Layout) })
}

func (a *App) ListDir(req ListRequest) Result[vault.DirectoryPage] {
	return within(a, req.SessionRef, func(s *active) (vault.DirectoryPage, error) {
		return s.vault.List(s.ctx, req.DirID, req.Cursor, req.Limit)
	})
}

func (a *App) ReadFile(req FileRequest) Result[vault.Document] {
	return within(a, req.SessionRef, func(s *active) (vault.Document, error) {
		doc, err := s.vault.Read(req.FileID)
		if err == nil && s.index != nil {
			s.index.RememberOpened(doc.Path)
		}
		return doc, err
	})
}

func (a *App) RefreshFile(req FileRequest) Result[vault.Document] {
	return within(a, req.SessionRef, func(s *active) (vault.Document, error) { return s.vault.Refresh(req.FileID) })
}

func (a *App) ResolveLink(req LinkRequest) Result[vault.Node] {
	return within(a, req.SessionRef, func(s *active) (vault.Node, error) { return s.vault.Resolve(req.FromID, req.Target) })
}

func (a *App) CreateDir(req CreateRequest) Result[vault.Node] {
	return within(a, req.SessionRef, func(s *active) (vault.Node, error) { return a.create(s, req.CreateInput, true) })
}

func (a *App) CreateNote(req CreateRequest) Result[vault.Node] {
	return within(a, req.SessionRef, func(s *active) (vault.Node, error) { return a.create(s, req.CreateInput, false) })
}

func (a *App) create(s *active, input vault.CreateInput, folder bool) (vault.Node, error) {
	if err := s.allowVaultWrite(); err != nil {
		return vault.Node{}, err
	}
	node, err := s.vault.Create(s.ctx, input, folder)
	if err == nil {
		s.invalidateAttachmentScanLocked()
		if s.index != nil {
			s.index.Notify(node.Path)
		}
		a.scheduleVaultAutoCommit(s, node.Path, node.Path)
	}
	return node, err
}

func (a *App) PutDraft(req PutDraftRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) { return Done{}, s.vault.PutDraft(req.DraftInput) })
}

func (a *App) ListDrafts(ref SessionRef) Result[vault.RecoverySnapshot] {
	return within(a, ref, func(s *active) (vault.RecoverySnapshot, error) {
		if s.gitTask != nil && s.gitTask.writes {
			return vault.RecoverySnapshot{}, gitversion.ErrBusy
		}
		return s.vault.CollectRecovery()
	})
}

func (a *App) ResolveDraft(req ResolveDraftRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) { return Done{}, s.vault.RemoveDraft(req.DraftID, req.Checksum) })
}

func (a *App) RestoreDraft(req ResolveDraftRequest) Result[vault.DraftEntry] {
	return within(a, req.SessionRef, func(s *active) (vault.DraftEntry, error) {
		return s.vault.RestoreDraft(req.DraftID, req.Checksum)
	})
}

func (a *App) DiscardBuffer(req DiscardRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) { return Done{}, s.vault.DiscardBuffer(req.FileID, req.EditSeq) })
}
