package assistant

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	ErrConfig       = errors.New("model configuration invalid")
	ErrPolicy       = errors.New("local model disabled")
	ErrUnconfigured = errors.New("model unconfigured")
	ErrCredentials  = errors.New("credential store unavailable")
)

const (
	LocalOnly       = "LOCAL_ONLY"
	Off             = "OFF"
	defaultEndpoint = "http://127.0.0.1:8080/v1"
)

type Settings struct {
	Mode          string `json:"mode"`
	BaseURL       string `json:"baseUrl"`
	Model         string `json:"model"`
	ContextTokens int    `json:"contextTokens"`
	OutputTokens  int    `json:"outputTokens"`
}

type SettingsView struct {
	Settings
	HasSecret bool `json:"hasSecret"`
}

type profile struct {
	Settings
	SecretScope string `json:"secretScope,omitempty"`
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
	if s.Mode != LocalOnly && s.Mode != Off {
		return ErrConfig
	}
	if _, err := localEndpoint(s.BaseURL); err != nil {
		return err
	}
	if !validModel(s.Model) || s.ContextTokens < 512 || s.ContextTokens > 262144 ||
		s.OutputTokens < 1 || s.OutputTokens >= s.ContextTokens {
		return ErrConfig
	}
	return nil
}

func (p Profiles) load() (profile, map[string]json.RawMessage, error) {
	fields, err := vault.ReadConfig(p.home)
	if err != nil {
		return profile{}, nil, ErrConfig
	}
	current := profile{Settings: Settings{Mode: LocalOnly, BaseURL: defaultEndpoint, ContextTokens: 8192, OutputTokens: 1024}}
	if raw, present := fields["assistant"]; present &&
		(string(raw) == "null" || json.Unmarshal(raw, &current) != nil) {
		return profile{}, nil, ErrConfig
	}
	if err := current.validate(); err != nil {
		return profile{}, nil, err
	}
	return current, fields, nil
}

func (p Profiles) View() (SettingsView, error) {
	current, _, err := p.load()
	if err != nil {
		return SettingsView{}, err
	}
	secret, err := p.secret(current)
	return SettingsView{Settings: current.Settings, HasSecret: secret != ""}, err
}

func (p Profiles) Save(settings Settings) (SettingsView, error) {
	if err := settings.validate(); err != nil {
		return SettingsView{}, err
	}
	current, fields, err := p.load()
	if err != nil {
		return SettingsView{}, err
	}
	if current.BaseURL != settings.BaseURL {
		current.SecretScope = uuid.NewString()
	}
	current.Settings = settings
	section := make(map[string]json.RawMessage)
	if raw := fields["assistant"]; raw != nil {
		if err := json.Unmarshal(raw, &section); err != nil {
			return SettingsView{}, ErrConfig
		}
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
	secret, err := p.secret(current)
	if err != nil {
		return SettingsView{}, err
	}
	if err := vault.WriteConfig(p.home, fields); err != nil {
		return SettingsView{}, err
	}
	return SettingsView{Settings: settings, HasSecret: secret != ""}, nil
}

func (p Profiles) SetSecret(secret string) (SettingsView, error) {
	current, _, err := p.load()
	if err != nil {
		return SettingsView{}, err
	}
	if secret == "" {
		err = p.secrets.remove(p.target)
	} else {
		if !validSecret(secret) {
			return SettingsView{}, ErrCredentials
		}
		err = p.secrets.write(p.target, secretPrefix(current)+secret)
	}
	if err != nil {
		return SettingsView{}, err
	}
	return SettingsView{Settings: current.Settings, HasSecret: secret != ""}, nil
}

func validSecret(value string) bool {
	return len(value) <= 2048 && strings.IndexFunc(value, func(r rune) bool { return r < 33 || r > 126 }) == -1
}

func secretPrefix(p profile) string { return p.BaseURL + "\n" + p.SecretScope + "\n" }

func (p Profiles) secret(current profile) (string, error) {
	raw, err := p.secrets.read(p.target)
	if err != nil {
		return "", err
	}
	if value, ok := strings.CutPrefix(raw, secretPrefix(current)); ok && validSecret(value) {
		return value, nil
	}
	return "", nil
}
