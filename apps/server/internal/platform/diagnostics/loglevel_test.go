package diagnostics

import (
	"github.com/rs/zerolog"
	"testing"
)

func TestParseLogLevel(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  zerolog.Level
	}{
		{"", zerolog.InfoLevel}, {"  eRrOr ", zerolog.ErrorLevel},
		{"warning", zerolog.WarnLevel}, {"WARN", zerolog.WarnLevel},
		{"info", zerolog.InfoLevel}, {"debug", zerolog.DebugLevel},
	} {
		got, err := ParseLogLevel(tc.input)
		if err != nil || got != tc.want {
			t.Errorf("%q: %v %v", tc.input, got, err)
		}
	}
	for _, value := range []string{"TRACE", "OFF", "0", "INFO,DEBUG", "false"} {
		if _, err := ParseLogLevel(value); err == nil {
			t.Errorf("accepted invalid log level %q", value)
		}
	}
}
