BEGIN;
-- Downgrading removes the private sealed continuation evidence and any
-- window that depended on it. Other windows from older versions survive.
DELETE FROM discovery_result_windows WHERE taxonomy_mapping_sealed IS NOT NULL;
ALTER TABLE discovery_result_windows DROP CONSTRAINT discovery_result_window_taxonomy_mapping_check;
ALTER TABLE discovery_result_windows DROP COLUMN taxonomy_mapping_sealed, DROP COLUMN taxonomy_mapping_format;
COMMIT;
