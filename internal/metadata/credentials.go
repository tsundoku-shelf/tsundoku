package metadata

import (
	"encoding/json"
	"errors"
	"strings"
)

// ParseCredentials reads the stored credentials of a provider with several fields: a JSON object
// that maps field names to values. Every declared field must be present and not empty. Unknown
// keys are ignored.
func ParseCredentials(info Info, s string) (map[string]string, error) {
	var m map[string]string
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil, errors.New("credentials must be a JSON object")
	}
	out := make(map[string]string, len(info.Fields()))
	for _, f := range info.Fields() {
		v := strings.TrimSpace(m[f.Name])
		if v == "" {
			return nil, errors.New("credential field " + f.Name + " is missing")
		}
		out[f.Name] = v
	}
	return out, nil
}

// ValidateCredentials checks what an admin entered before it is stored. Providers with a single
// field take the value as it is; those with several need the JSON object of ParseCredentials.
func ValidateCredentials(info Info, s string) error {
	if len(info.Fields()) <= 1 {
		return nil
	}
	_, err := ParseCredentials(info, s)
	return err
}
