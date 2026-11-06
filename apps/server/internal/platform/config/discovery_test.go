package config

import "testing"

func TestDiscoveryPreviewDefaultsOffAndRejectsInvalidFlag(t *testing.T) {
	t.Setenv("DISCOVERY_INTERPRET_PREVIEW", "")
	if envBool("DISCOVERY_INTERPRET_PREVIEW", false) {
		t.Fatal("interpretation preview enabled by default")
	}
	t.Setenv("DISCOVERY_INTERPRET_PREVIEW", "not-a-boolean")
	if envBool("DISCOVERY_INTERPRET_PREVIEW", false) {
		t.Fatal("invalid flag enabled interpretation preview")
	}
	t.Setenv("DISCOVERY_INTERPRET_PREVIEW", "true")
	if !envBool("DISCOVERY_INTERPRET_PREVIEW", false) {
		t.Fatal("explicit preview flag not honored")
	}
}
