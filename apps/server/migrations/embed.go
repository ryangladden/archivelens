package migrations

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// Sources is the ordered, immutable migration set shipped with the server binary.
//
//go:embed *.up.sql v0.0.2.sha256
var Sources embed.FS

type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

func All() ([]Migration, error) {
	entries, err := fs.ReadDir(Sources, ".")
	if err != nil {
		return nil, err
	}
	result := make([]Migration, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		if len(name) < 8 || name[6] != '_' {
			return nil, fmt.Errorf("invalid migration filename")
		}
		version, err := strconv.Atoi(name[:6])
		if err != nil || version != len(result)+1 {
			return nil, fmt.Errorf("nonconsecutive migration version")
		}
		raw, err := Sources.ReadFile(name)
		if err != nil {
			return nil, err
		}
		sql, err := transactionBody(version, string(raw))
		if err != nil {
			return nil, err
		}
		result = append(result, Migration{version, name, sql, fmt.Sprintf("%x", sha256.Sum256(raw))})
	}
	if err := validateHistorical(result); err != nil {
		return nil, err
	}
	return result, nil
}

// Freeze the exact historical SQL shipped in v0.0.2. A new image may append
// migrations, but it must not silently rebaseline a v0.0.2 database against
// modified old SQL that never ran there.
func validateHistorical(files []Migration) error {
	raw, err := Sources.ReadFile("v0.0.2.sha256")
	if err != nil {
		return fmt.Errorf("historical migration manifest unavailable: %w", err)
	}
	lines := strings.Fields(strings.TrimSpace(string(raw)))
	if len(lines) != 82 || len(files) < 41 {
		return fmt.Errorf("historical migration manifest incomplete")
	}
	for i := 0; i < 41; i++ {
		if files[i].Checksum != lines[2*i] || files[i].Name != lines[2*i+1] {
			return fmt.Errorf("historical migration %06d changed", i+1)
		}
	}
	return nil
}

// Historical scripts with their own transaction envelope must not commit the
// runner's transaction before the migration-history row is written. Only these
// audited versions are unwrapped; an unexpected transaction directive fails.
func transactionBody(version int, sql string) (string, error) {
	trimmed := strings.TrimSpace(sql)
	wrapped := version == 35 || version == 36 || version == 37 || version == 38 || version == 39 || version == 41
	if wrapped {
		if !strings.HasPrefix(trimmed, "BEGIN;\n") || !strings.HasSuffix(trimmed, "\nCOMMIT;") {
			return "", fmt.Errorf("migration %06d transaction envelope changed", version)
		}
		trimmed = strings.TrimSuffix(strings.TrimPrefix(trimmed, "BEGIN;\n"), "\nCOMMIT;")
	}
	for _, line := range strings.Split(trimmed, "\n") {
		if line == "BEGIN;" || line == "COMMIT;" || line == "ROLLBACK;" {
			return "", fmt.Errorf("migration %06d contains an unexpected transaction directive", version)
		}
	}
	return trimmed, nil
}
