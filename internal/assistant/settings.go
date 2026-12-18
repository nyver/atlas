package assistant

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	ErrConfig       = errors.New("model configuration invalid")
	ErrPolicy       = errors.New("assistant policy denied")
	ErrUnconfigured = errors.New("model unconfigured")
	ErrCredentials  = errors.New("credential store unavailable")
)

const (
	LocalOnly       = "LOCAL_ONLY"
	Off             = "OFF"
	ExternalReview  = "EXTERNAL_REVIEW"
	LocalProfile    = "local"
	RouterProfile   = "router"
	defaultEndpoint = "http://127.0.0.1:8080/v1"
	routerEndpoint  = "https://openrouter.ai/api/v1"
)

type Settings struct {
	Mode          string   `json:"mode"`
	ProfileID     string   `json:"profileId"`
	BaseURL       string   `json:"baseUrl"`
	Model         string   `json:"model"`
	ContextTokens int      `json:"contextTokens"`
	OutputTokens  int      `json:"outputTokens"`
	AllowDirs     []string `json:"externalAllowDirs"`
	DenyPaths     []string `json:"externalDenyPaths"`
}

type SettingsView struct {
	Settings
	HasSecret bool               `json:"hasSecret"`
	Profiles  []ModelProfileView `json:"profiles"`
}

type profile struct {
	Settings
	SecretScope string
}

type modelProfile struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	BaseURL       string `json:"baseUrl,omitempty"`
	Model         string `json:"model"`
	ContextTokens int    `json:"contextTokens"`
	OutputTokens  int    `json:"outputTokens"`
	SecretScope   string `json:"secretScope,omitempty"`
}

type ModelProfileView struct {
	ID            string `json:"id"`
	BaseURL       string `json:"baseUrl"`
	Model         string `json:"model"`
	ContextTokens int    `json:"contextTokens"`
	OutputTokens  int    `json:"outputTokens"`
	HasSecret     bool   `json:"hasSecret"`
}

type configuration struct {
	Mode      string         `json:"mode"`
	Active    string         `json:"activeProfileId"`
	AllowDirs []string       `json:"externalAllowDirs"`
	DenyPaths []string       `json:"externalDenyPaths"`
	Profiles  []modelProfile `json:"profiles"`
}

func (c configuration) selected() profile {
	for _, entry := range c.Profiles {
		if entry.ID == c.Active {
			return c.forModel(entry)
		}
	}
	return profile{}
}

func (c configuration) forModel(entry modelProfile) profile {
	return profile{Settings: Settings{
		Mode: c.Mode, ProfileID: entry.ID, BaseURL: entry.BaseURL, Model: entry.Model,
		ContextTokens: entry.ContextTokens, OutputTokens: entry.OutputTokens,
		AllowDirs: c.AllowDirs, DenyPaths: c.DenyPaths,
	}, SecretScope: entry.SecretScope}
}

func (p profile) same(other profile) bool {
	return p.Mode == other.Mode && p.ProfileID == other.ProfileID && p.BaseURL == other.BaseURL &&
		p.Model == other.Model && p.ContextTokens == other.ContextTokens && p.OutputTokens == other.OutputTokens &&
		p.SecretScope == other.SecretScope && slices.Equal(p.AllowDirs, other.AllowDirs) && slices.Equal(p.DenyPaths, other.DenyPaths)
}

type credentials interface {
	read(string) (string, error)
	write(string, string) error
	remove(string) error
}

type Profiles struct {
	home, target string
	secrets      credentials
}

func NewProfiles(home, vaultID string) Profiles {
	return Profiles{home: home, target: "Atlas/" + vaultID + "/local", secrets: windowsCredentials{}}
}

func localEndpoint(raw string) (string, error) {
	if len(raw) > 100 {
		return "", ErrConfig
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Opaque != "" ||
		u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") || u.RawPath != "" || u.Path != "/v1" {
		return "", ErrConfig
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil || (host != "127.0.0.1" && host != "::1") {
		return "", ErrConfig
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
		return "", ErrConfig
	}
	return "http://" + net.JoinHostPort(host, port) + "/v1", nil
}

func validModel(model string) bool {
	return len(model) <= 256 && utf8.ValidString(model) && strings.TrimSpace(model) == model &&
		strings.IndexFunc(model, unicode.IsControl) == -1
}

func (s Settings) validate() error {
	if s.Mode != LocalOnly && s.Mode != Off && s.Mode != ExternalReview {
		return ErrConfig
	}
	switch s.ProfileID {
	case LocalProfile:
		if _, err := localEndpoint(s.BaseURL); err != nil {
			return err
		}
	case RouterProfile:
		if s.BaseURL != "" {
			return ErrConfig
		}
	default:
		return ErrConfig
	}
	if !validModel(s.Model) || s.ContextTokens < 512 || s.ContextTokens > 262144 ||
		s.OutputTokens < 1 || s.OutputTokens >= s.ContextTokens {
		return ErrConfig
	}
	return nil
}

func (s Settings) permit() error {
	if s.Mode == Off {
		return errors.Join(ErrPolicy, errPolicyOff)
	}
	if s.Mode != LocalOnly && s.Mode != ExternalReview {
		return ErrPolicy
	}
	if s.ProfileID != "" && s.ProfileID != LocalProfile && s.ProfileID != RouterProfile {
		return ErrConfig
	}
	if s.ProfileID == RouterProfile && s.Mode != ExternalReview {
		return errors.Join(ErrPolicy, errPolicyLocal)
	}
	return nil
}

var (
	errPolicyOff   = errors.New("assistant disabled")
	errPolicyLocal = errors.New("external models disabled")
	errPolicyPaths = errors.New("no externally allowed sources in area")
)

func PolicyExplanation(err error) string {
	switch {
	case errors.Is(err, errPolicyOff):
		return "Ассистент отключён для этой базы."
	case errors.Is(err, errPolicyLocal):
		return "Политика базы разрешает только локальную модель."
	case errors.Is(err, errPolicyPaths):
		return "В выбранной области нет путей, разрешённых для внешней передачи."
	default:
		return "Политика базы запрещает запрос."
	}
}

func validPolicyPaths(values []string) bool {
	if len(values) > 64 {
		return false
	}
	for _, name := range values {
		if name != "." && (len(name) > 1024 || !vault.IndexPathAllowed(name)) {
			return false
		}
	}
	return true
}

func (p Profiles) read() (configuration, map[string]json.RawMessage, map[string]json.RawMessage, error) {
	fields, err := vault.ReadConfig(p.home)
	if err != nil {
		return configuration{}, nil, nil, ErrConfig
	}
	section := make(map[string]json.RawMessage)
	if raw, present := fields["assistant"]; present && (json.Unmarshal(raw, &section) != nil || section == nil) {
		return configuration{}, nil, nil, ErrConfig
	}
	current := configuration{Mode: LocalOnly, Active: LocalProfile, AllowDirs: []string{}, DenyPaths: []string{},
		Profiles: []modelProfile{
			{ID: LocalProfile, Provider: "llama", BaseURL: defaultEndpoint, ContextTokens: 8192, OutputTokens: 1024},
			{ID: RouterProfile, Provider: "openrouter", ContextTokens: 8192, OutputTokens: 1024},
		}}
	raw := fields["assistant"]
	if section["profiles"] != nil || section["activeProfileId"] != nil ||
		section["externalAllowDirs"] != nil || section["externalDenyPaths"] != nil {
		current = configuration{}
		if json.Unmarshal(raw, &current) != nil || !current.valid() {
			return configuration{}, nil, nil, ErrConfig
		}
	} else if raw != nil {
		local := &current.Profiles[0]
		legacy := struct {
			Mode string `json:"mode"`
			modelProfile
		}{Mode: LocalOnly, modelProfile: *local}
		if json.Unmarshal(raw, &legacy) != nil || (legacy.Mode != LocalOnly && legacy.Mode != Off) {
			return configuration{}, nil, nil, ErrConfig
		}
		current.Mode = legacy.Mode
		legacy.ID, legacy.Provider = LocalProfile, "llama"
		*local = legacy.modelProfile
		if !current.valid() {
			return configuration{}, nil, nil, ErrConfig
		}
	}
	return current, fields, section, nil
}

func (c configuration) valid() bool {
	if c.AllowDirs == nil || c.DenyPaths == nil || !validPolicyPaths(c.AllowDirs) || !validPolicyPaths(c.DenyPaths) ||
		len(c.Profiles) != 2 || c.selected().ProfileID == "" {
		return false
	}
	seen := map[string]bool{}
	for _, entry := range c.Profiles {
		if seen[entry.ID] || c.forModel(entry).validate() != nil ||
			(entry.ID == LocalProfile && entry.Provider != "llama") ||
			(entry.ID == RouterProfile && entry.Provider != "openrouter") {
			return false
		}
		seen[entry.ID] = true
	}
	return true
}

func (p Profiles) load() (profile, error) {
	current, _, _, err := p.read()
	return current.selected(), err
}

// loadProfile selects a specific profile for user commands; the caller still
// checks the vault policy through permit before any network call.
func (p Profiles) loadProfile(id string) (profile, error) {
	current, _, _, err := p.read()
	if err != nil {
		return profile{}, err
	}
	for _, entry := range current.Profiles {
		if entry.ID == id {
			return current.forModel(entry), nil
		}
	}
	return profile{}, ErrConfig
}

func (p Profiles) view(current configuration) (SettingsView, error) {
	view := SettingsView{Settings: current.selected().Settings}
	for _, entry := range current.Profiles {
		secret, err := p.secret(current.forModel(entry))
		if err != nil {
			return SettingsView{}, err
		}
		item := ModelProfileView{entry.ID, entry.BaseURL, entry.Model, entry.ContextTokens, entry.OutputTokens, secret != ""}
		view.Profiles = append(view.Profiles, item)
		if entry.ID == current.Active {
			view.HasSecret = item.HasSecret
		}
	}
	return view, nil
}

func (p Profiles) View() (SettingsView, error) {
	current, _, _, err := p.read()
	if err != nil {
		return SettingsView{}, err
	}
	return p.view(current)
}

func (p Profiles) Save(settings Settings) (SettingsView, error) {
	if settings.ProfileID == "" {
		settings.ProfileID = LocalProfile
	}
	if err := settings.validate(); err != nil {
		return SettingsView{}, err
	}
	current, fields, section, err := p.read()
	if err != nil {
		return SettingsView{}, err
	}
	current.Mode, current.Active = settings.Mode, settings.ProfileID
	if settings.AllowDirs != nil {
		current.AllowDirs = settings.AllowDirs
	}
	if settings.DenyPaths != nil {
		current.DenyPaths = settings.DenyPaths
	}
	for i := range current.Profiles {
		entry := &current.Profiles[i]
		if entry.ID == settings.ProfileID {
			if entry.BaseURL != settings.BaseURL {
				entry.SecretScope = uuid.NewString()
			}
			entry.BaseURL, entry.Model = settings.BaseURL, settings.Model
			entry.ContextTokens, entry.OutputTokens = settings.ContextTokens, settings.OutputTokens
		}
	}
	if !current.valid() {
		return SettingsView{}, ErrConfig
	}
	for _, legacy := range []string{"baseUrl", "model", "contextTokens", "outputTokens", "secretScope"} {
		delete(section, legacy)
	}
	encoded, err := json.Marshal(current)
	if err != nil {
		return SettingsView{}, err
	}
	if err := json.Unmarshal(encoded, &section); err != nil {
		return SettingsView{}, err
	}
	fields["assistant"], err = json.Marshal(section)
	if err != nil {
		return SettingsView{}, err
	}
	view, err := p.view(current)
	if err != nil {
		return SettingsView{}, err
	}
	if err := vault.WriteConfig(p.home, fields); err != nil {
		return SettingsView{}, err
	}
	return view, nil
}

func (p Profiles) SetSecret(expected, secret string) (SettingsView, error) {
	current, _, _, err := p.read()
	if err != nil {
		return SettingsView{}, err
	}
	selected := current.selected()
	if expected != "" && expected != selected.ProfileID {
		return SettingsView{}, ErrStale
	}
	target := p.targetFor(selected)
	view, err := p.view(current)
	if err != nil {
		return SettingsView{}, err
	}
	if secret == "" {
		err = p.secrets.remove(target)
	} else {
		if !validSecret(secret) {
			return SettingsView{}, ErrCredentials
		}
		err = p.secrets.write(target, secretPrefix(selected)+secret)
	}
	if err != nil {
		return SettingsView{}, err
	}
	view.HasSecret = secret != ""
	for i := range view.Profiles {
		if view.Profiles[i].ID == selected.ProfileID {
			view.Profiles[i].HasSecret = view.HasSecret
		}
	}
	return view, nil
}

func validSecret(value string) bool {
	return len(value) <= 2048 && strings.IndexFunc(value, func(r rune) bool { return r < 33 || r > 126 }) == -1
}

func secretPrefix(p profile) string {
	if p.ProfileID == RouterProfile {
		return routerEndpoint + "\n"
	}
	return p.BaseURL + "\n" + p.SecretScope + "\n"
}

func (p Profiles) targetFor(current profile) string {
	if current.ProfileID == RouterProfile {
		return strings.TrimSuffix(p.target, "/local") + "/router"
	}
	return p.target
}

// ForgetSecrets does not read the configuration. Both credential names remain
// known even when the profile's service files have already been removed.
func (p Profiles) ForgetSecrets() error {
	return errors.Join(p.secrets.remove(p.target), p.secrets.remove(p.targetFor(profile{
		Settings: Settings{ProfileID: RouterProfile},
	})))
}

func (p Profiles) HasStoredSecrets() (bool, error) {
	local, localErr := p.secrets.read(p.target)
	router, routerErr := p.secrets.read(p.targetFor(profile{Settings: Settings{ProfileID: RouterProfile}}))
	return local != "" || router != "", errors.Join(localErr, routerErr)
}

func (p Profiles) secret(current profile) (string, error) {
	raw, err := p.secrets.read(p.targetFor(current))
	if err != nil {
		return "", err
	}
	if value, ok := strings.CutPrefix(raw, secretPrefix(current)); ok && validSecret(value) {
		return value, nil
	}
	return "", nil
}
