package gitversion

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"atlas/internal/platform"
	"atlas/internal/vault"
)

type SyncDestination struct {
	Action        string `json:"action"`
	Branch        string `json:"branch"`
	Remote        string `json:"remote"`
	Target        string `json:"target"`
	Transport     string `json:"transport"`
	SafeRemote    string `json:"safeRemote"`
	PushTransport string `json:"pushTransport,omitempty"`
	SafePushURL   string `json:"safePushRemote,omitempty"`
}

type SyncDiagnosis struct {
	Action        string `json:"action"`
	Transport     string `json:"transport"`
	SafeRemote    string `json:"safeRemote"`
	Category      string `json:"category"`
	Hint          string `json:"hint"`
	Readable      bool   `json:"readable"`
	ReadCategory  string `json:"readCategory"`
	PushTransport string `json:"pushTransport,omitempty"`
	SafePushURL   string `json:"safePushRemote,omitempty"`
	PushChecked   bool   `json:"pushChecked"`
	PushReadable  bool   `json:"pushReadable"`
	PushCategory  string `json:"pushCategory,omitempty"`
	PushUncertain bool   `json:"pushUncertain"`
	CheckedAt     string `json:"checkedAt"`
}

func sanitizeRemote(raw string) (transport, safe string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "unknown", ""
	}
	if strings.Contains(trimmed, "://") {
		parsed, err := url.Parse(trimmed)
		if err == nil && parsed.Scheme != "" {
			scheme := strings.ToLower(parsed.Scheme)
			host := parsed.Hostname()
			if parsed.Port() != "" {
				host += ":" + parsed.Port()
			}
			safe := scheme + "://"
			if host != "" {
				safe += host
			}
			switch scheme {
			case "https", "http":
				return scheme, safe
			case "ssh", "git+ssh", "ssh+git":
				return "ssh", "ssh://" + host
			case "git":
				return "git", safe
			case "file":
				return "local", "локальный путь"
			default:
				return scheme, safe
			}
		}
	}
	// scp-like syntax: [user@]host:path. Windows drive letters are local paths.
	if len(trimmed) >= 2 && trimmed[1] == ':' && (trimmed[0] >= 'a' && trimmed[0] <= 'z' || trimmed[0] >= 'A' && trimmed[0] <= 'Z') {
		return "local", "локальный путь"
	}
	if colon := strings.IndexByte(trimmed, ':'); colon > 0 && !strings.Contains(trimmed[:colon], "/") && !strings.Contains(trimmed[:colon], "\\") {
		host := trimmed[:colon]
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		if host != "" {
			return "ssh", "ssh://" + host
		}
	}
	return "local", "локальный путь"
}

func hintForCategory(category string) string {
	switch category {
	case "ok":
		return "Доступ подтверждён."
	case "tls_certificate":
		return "Проверьте цепочку доверия сертификата сервера в системном хранилище Windows. Не отключайте проверку TLS."
	case "tls_hostname":
		return "Проверьте, что имя хоста в адресе remote совпадает с сертификатом сервера."
	case "ssh_host_key":
		return "Сверьте отпечаток ключа хоста в known_hosts. Не отключайте проверку ключа хоста."
	case "credentials":
		return "Проверьте учётные данные в штатном хранилище Git или ключ SSH в агенте."
	case "access":
		return "Проверьте права учётной записи на чтение или запись этой ветки."
	case "network":
		return "Проверьте сеть, DNS, VPN или прокси и повторите проверку."
	case "timeout":
		return "Сервер не ответил вовремя. Проверьте доступность сети и повторите проверку."
	default:
		return "Git не сообщил однозначную причину. Проверьте состояние remote вручную."
	}
}

// classifyGitError maps bounded stderr to a safe category. Raw stderr is never
// returned to the UI or written to logs.
func classifyGitError(stderr, transport string, timedOut bool) (category, hint string) {
	reason := strings.ToLower(stderr)
	if timedOut {
		return "timeout", hintForCategory("timeout")
	}
	switch {
	case containsAny(reason, "hostname mismatch", "does not match", "subject name", "alternative certificate", "certificate subject"):
		return "tls_hostname", hintForCategory("tls_hostname")
	case containsAny(reason, "host key verification failed", "remote host identification has changed", "offending", "no matching host key"):
		return "ssh_host_key", hintForCategory("ssh_host_key")
	case containsAny(reason, "authentication failed", "could not read username", "could not read password",
		"terminal prompts disabled", "permission denied (publickey", "publickey", "invalid username or password",
		"logon failed", "authentication required", "401 unauthorized"):
		return "credentials", hintForCategory("credentials")
	case containsAny(reason, "certificate verification failed", "certificate verify failed", "unable to get local issuer",
		"self-signed certificate", "self signed certificate", "ssl certificate problem", "certificate has expired",
		"crl", "schannel"):
		return "tls_certificate", hintForCategory("tls_certificate")
	case containsAny(reason, "403", "forbidden", "permission denied", "access rights", "does not appear to be a git repository",
		"repository not found", "pre-receive hook declined"):
		return "access", hintForCategory("access")
	case containsAny(reason, "timed out", "timeout"):
		return "timeout", hintForCategory("timeout")
	case containsAny(reason, "could not resolve host", "failed to connect", "connection refused", "connection reset",
		"network is unreachable", "unexpected disconnect", "early eof", "unable to access", "couldn't connect",
		"could not connect", "proxy", "no route to host", "connection closed"):
		return "network", hintForCategory("network")
	default:
		return "unknown", hintForCategory("unknown")
	}
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

func (r *Repository) diagnoseDestination(ctx context.Context, action string) (destination, string, destination, error) {
	if action != "fetch" && action != "pull" && action != "push" {
		return destination{}, "", destination{}, vault.ErrOperation
	}
	state, err := r.readStatus(ctx)
	if err != nil {
		return destination{}, "", destination{}, err
	}
	if state.Branch == "" {
		return destination{}, "", destination{}, ErrDetached
	}
	if state.Head == "" || state.Upstream == "" {
		return destination{}, "", destination{}, ErrUpstream
	}
	readAction := "fetch"
	if action == "push" {
		readAction = "fetch"
	}
	readDest, err := r.destination(ctx, state, readAction)
	if err != nil {
		return destination{}, "", destination{}, err
	}
	pushDest := readDest
	if action == "push" {
		pushDest, err = r.destination(ctx, state, "push")
		if err != nil {
			return destination{}, "", destination{}, err
		}
	}
	return readDest, state.Branch, pushDest, nil
}

func (r *Repository) DescribeSync(ctx context.Context, action string) (SyncDestination, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return SyncDestination{}, err
	}
	settings, err := r.Settings()
	if err != nil || !settings.Remote {
		if err == nil {
			err = ErrRemote
		}
		return SyncDestination{}, err
	}
	readDest, branch, pushDest, err := r.diagnoseDestination(ctx, action)
	if err != nil {
		return SyncDestination{}, err
	}
	transport, safe := sanitizeRemote(readDest.url)
	out := SyncDestination{
		Action: action, Branch: branch, Remote: readDest.remote, Target: readDest.ref,
		Transport: transport, SafeRemote: safe,
	}
	if action == "push" {
		out.PushTransport, out.SafePushURL = sanitizeRemote(pushDest.url)
	}
	return out, nil
}

func (r *Repository) runDiagnoseCommand(ctx context.Context, repository, ref string) (bool, string, bool, error) {
	settings, err := r.Settings()
	if err != nil {
		return false, "", false, err
	}
	if !settings.Trusted {
		return false, "", false, ErrUntrusted
	}
	if !settings.Available {
		return false, "", false, ErrUnavailable
	}
	dir, err := r.openRoot()
	if err != nil {
		return false, "", false, err
	}
	marker, markerErr := dir.Stat(".git")
	dir.Close()
	if markerErr != nil || marker.ID != settings.gitID {
		return false, "", false, ErrStale
	}
	prefix := []string{"--no-pager", "--no-optional-locks", "--literal-pathspecs", "-c", "color.ui=false",
		"-c", "core.fsmonitor=false", "-c", "core.quotePath=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}
	args := append(prefix, "ls-remote", "--heads", repository, ref)
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	output, runErr := platform.RunProcess(runCtx, r.exe, r.root, args, r.environment(), nil, 128<<10, 32<<10)
	stderr := strings.ToValidUTF8(string(output.Stderr), "?")
	timedOut := errors.Is(runErr, context.DeadlineExceeded) || errors.Is(runCtx.Err(), context.DeadlineExceeded)
	if timedOut {
		return false, stderr, true, ErrTimeout
	}
	if errors.Is(runErr, platform.ErrProcessLimit) {
		return false, stderr, false, vault.ErrExceeded
	}
	if runErr != nil {
		return false, stderr, false, runErr
	}
	if output.ExitCode == 0 {
		return true, "", false, nil
	}
	return false, stderr, false, nil
}

func (r *Repository) DiagnoseSync(ctx context.Context, action, remote, target string) (SyncDiagnosis, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return SyncDiagnosis{}, err
	}
	settings, err := r.Settings()
	if err != nil || !settings.Remote {
		if err == nil {
			err = ErrRemote
		}
		return SyncDiagnosis{}, err
	}
	if action != "fetch" && action != "pull" && action != "push" {
		return SyncDiagnosis{}, vault.ErrOperation
	}
	readDest, _, pushDest, err := r.diagnoseDestination(ctx, action)
	if err != nil {
		return SyncDiagnosis{}, err
	}
	if remote == "" || target == "" || remote != readDest.remote || target != readDest.ref {
		return SyncDiagnosis{}, ErrStale
	}
	transport, safe := sanitizeRemote(readDest.url)
	diagnosis := SyncDiagnosis{
		Action: action, Transport: transport, SafeRemote: safe, CheckedAt: time.Now().UTC().Format(time.RFC3339),
	}
	readable, stderr, timedOut, runErr := r.runDiagnoseCommand(ctx, readDest.remote, readDest.ref)
	if runErr != nil && !errors.Is(runErr, ErrTimeout) {
		return SyncDiagnosis{}, runErr
	}
	if readable {
		diagnosis.Readable = true
		diagnosis.ReadCategory = "ok"
	} else {
		category, _ := classifyGitError(stderr, transport, timedOut || errors.Is(runErr, ErrTimeout))
		diagnosis.ReadCategory = category
	}
	diagnosis.Category = diagnosis.ReadCategory
	diagnosis.Hint = hintForCategory(diagnosis.Category)
	if action == "push" {
		diagnosis.PushTransport, diagnosis.SafePushURL = sanitizeRemote(pushDest.url)
		diagnosis.PushChecked = true
		if pushDest.url == readDest.url {
			diagnosis.PushReadable = diagnosis.Readable
			diagnosis.PushCategory = diagnosis.ReadCategory
		} else {
			pushReadable, pushStderr, pushTimedOut, pushErr := r.runDiagnoseCommand(ctx, pushDest.url, pushDest.ref)
			if pushErr != nil && !errors.Is(pushErr, ErrTimeout) {
				diagnosis.PushReadable = false
				diagnosis.PushCategory = "unknown"
				diagnosis.PushUncertain = true
			} else if pushReadable {
				diagnosis.PushReadable = true
				diagnosis.PushCategory = "ok"
			} else {
				category, _ := classifyGitError(pushStderr, diagnosis.PushTransport, pushTimedOut || errors.Is(pushErr, ErrTimeout))
				diagnosis.PushCategory = category
				diagnosis.PushUncertain = category == "unknown"
			}
		}
		diagnosis.PushUncertain = diagnosis.PushUncertain || !diagnosis.PushReadable && diagnosis.PushCategory != "access" && diagnosis.PushCategory != "credentials" && diagnosis.PushCategory != "tls_certificate" && diagnosis.PushCategory != "tls_hostname" && diagnosis.PushCategory != "ssh_host_key" && diagnosis.PushCategory != "network" && diagnosis.PushCategory != "timeout"
		if diagnosis.Readable && !diagnosis.PushReadable {
			diagnosis.Category = diagnosis.PushCategory
			diagnosis.Hint = "Адрес отправки недоступен. " + hintForCategory(diagnosis.PushCategory)
		} else if diagnosis.Readable && diagnosis.PushReadable {
			diagnosis.Category = "ok"
			diagnosis.Hint = "Доступ на чтение и отправку подтверждён."
		}
	} else if diagnosis.Readable {
		diagnosis.Category = "ok"
		diagnosis.Hint = "Доступ на чтение подтверждён."
	}
	return diagnosis, nil
}
