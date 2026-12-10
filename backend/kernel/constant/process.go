package constant

import (
	"errors"
	"strings"
)

// FindProcessMode is retained for configuration compatibility only. The fused
// proxy has no process lookup or process rules; rule parsing rejects them.
const (
	FindProcessStrict FindProcessMode = iota
	FindProcessAlways
	FindProcessOff
)

var validFindProcessModes = map[string]FindProcessMode{
	FindProcessStrict.String(): FindProcessStrict,
	FindProcessAlways.String(): FindProcessAlways,
	FindProcessOff.String():    FindProcessOff,
}

type FindProcessMode int32

func (m *FindProcessMode) UnmarshalText(data []byte) error { return m.Set(string(data)) }

func (m *FindProcessMode) Set(value string) error {
	mode, ok := validFindProcessModes[strings.ToLower(value)]
	if !ok {
		return errors.New("invalid find process mode")
	}
	*m = mode
	return nil
}

func (m FindProcessMode) MarshalText() ([]byte, error) { return []byte(m.String()), nil }

func (m FindProcessMode) String() string {
	switch m {
	case FindProcessAlways:
		return "always"
	case FindProcessOff:
		return "off"
	default:
		return "strict"
	}
}
