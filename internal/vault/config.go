package vault

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
)

var ErrConfig = errors.New("profile configuration invalid")

func ReadConfig(home string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	err := ReadJSON(filepath.Join(home, "config.json"), &fields)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]json.RawMessage{"schemaVersion": json.RawMessage("1")}, nil
	}
	if err != nil || string(fields["schemaVersion"]) != "1" {
		return nil, ErrConfig
	}
	return fields, nil
}

func WriteConfig(home string, fields map[string]json.RawMessage) error {
	return WriteJSON(filepath.Join(home, "config.json"), fields)
}
