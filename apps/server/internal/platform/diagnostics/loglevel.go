package diagnostics

import (
	"fmt"
	"strings"

	"github.com/rs/zerolog"
)

// ParseLogLevel rejects unknown values rather than silently disabling diagnostics.
func ParseLogLevel(value string) (zerolog.Level, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "":
		return zerolog.InfoLevel, nil
	case "ERROR":
		return zerolog.ErrorLevel, nil
	case "WARN", "WARNING":
		return zerolog.WarnLevel, nil
	case "INFO":
		return zerolog.InfoLevel, nil
	case "DEBUG":
		return zerolog.DebugLevel, nil
	default:
		return zerolog.NoLevel, fmt.Errorf("invalid ARCHIVELENS_LOG_LEVEL (expected ERROR, WARNING, INFO, or DEBUG)")
	}
}
