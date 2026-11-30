package migrations

import (
	"strings"
	"testing"
)

func TestEmbeddedMigrationSet(t *testing.T) {
	files, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 41 {
		t.Fatalf("unexpected latest migration: %d", len(files))
	}
	for i, file := range files {
		if file.Version != i+1 || file.SQL == "" || len(file.Checksum) != 64 {
			t.Fatalf("invalid embedded migration %d", i+1)
		}
		if strings.Contains(file.SQL, "\nCOMMIT;") {
			t.Fatalf("migration %d can commit outside runner history transaction", i+1)
		}
	}
}

func TestHistoricalBundleCannotBeSilentlyRebaselined(t *testing.T) {
	files, err := All()
	if err != nil { t.Fatal(err) }
	original := files[0].Checksum
	files[0].Checksum = strings.Repeat("0", 64)
	if err := validateHistorical(files); err == nil { t.Fatal("accepted modified historical SQL") }
	files[0].Checksum = original
	files[40].Name = "000041_replaced.up.sql"
	if err := validateHistorical(files); err == nil { t.Fatal("accepted renamed historical SQL") }
}

func TestTransactionEnvelopeMustMatchAuditedShape(t *testing.T) {
	for _, sql := range []string{"SELECT 1", "BEGIN;\nSELECT 1;\nCOMMIT;\nCOMMIT;", "BEGIN;\nSELECT 1;"} {
		if _, err := transactionBody(41, sql); err == nil {
			t.Fatalf("accepted unexpected envelope: %q", sql)
		}
	}
	if _, err := transactionBody(1, "BEGIN;\nSELECT 1;\nCOMMIT;"); err == nil {
		t.Fatal("accepted unaudited transaction")
	}
}
