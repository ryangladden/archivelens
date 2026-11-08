package config

import "testing"

func TestDiscoveryPlanDiagnosticsDefaultsOffAndRejectsInvalidFlag(t *testing.T) {
	t.Setenv("DISCOVERY_PLAN_DIAGNOSTICS", "")
	if envBool("DISCOVERY_PLAN_DIAGNOSTICS", false) { t.Fatal("diagnostic default enabled") }
	t.Setenv("DISCOVERY_PLAN_DIAGNOSTICS", "not-a-boolean")
	if envBool("DISCOVERY_PLAN_DIAGNOSTICS", false) { t.Fatal("invalid diagnostic flag enabled") }
	t.Setenv("DISCOVERY_PLAN_DIAGNOSTICS", "true")
	if !envBool("DISCOVERY_PLAN_DIAGNOSTICS", false) { t.Fatal("operator diagnostic flag ignored") }
}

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
