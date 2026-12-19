package vault

import "encoding/json"

const (
	MinAutoSaveDelay     = 2
	MaxAutoSaveDelay     = 60
	DefaultAutoSaveDelay = 5
)

type AutoSaveSettings struct {
	Enabled      bool `json:"enabled"`
	DelaySeconds int  `json:"delaySeconds"`
}

func DefaultAutoSaveSettings() AutoSaveSettings {
	return AutoSaveSettings{DelaySeconds: DefaultAutoSaveDelay}
}

func validAutoSave(settings AutoSaveSettings) bool {
	return settings.DelaySeconds >= MinAutoSaveDelay && settings.DelaySeconds <= MaxAutoSaveDelay
}

func ReadAutoSaveSettings(home string) (AutoSaveSettings, error) {
	result := DefaultAutoSaveSettings()
	fields, err := ReadConfig(home)
	if err != nil {
		return result, err
	}
	raw, present := fields["autosave"]
	if !present {
		return result, nil
	}
	var stored struct {
		Enabled      bool `json:"enabled"`
		DelaySeconds *int `json:"delaySeconds"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return DefaultAutoSaveSettings(), ErrConfig
	}
	result.Enabled = stored.Enabled
	if stored.DelaySeconds != nil {
		result.DelaySeconds = *stored.DelaySeconds
	}
	if !validAutoSave(result) {
		return DefaultAutoSaveSettings(), ErrConfig
	}
	return result, nil
}

func WriteAutoSaveSettings(home string, settings AutoSaveSettings) error {
	if !validAutoSave(settings) {
		return ErrOperation
	}
	fields, err := ReadConfig(home)
	if err != nil {
		return err
	}
	if fields == nil {
		fields = map[string]json.RawMessage{"schemaVersion": json.RawMessage("1")}
	}
	if _, present := fields["schemaVersion"]; !present {
		fields["schemaVersion"] = json.RawMessage("1")
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	fields["autosave"] = encoded
	return WriteConfig(home, fields)
}
