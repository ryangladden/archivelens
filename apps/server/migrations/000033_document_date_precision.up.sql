-- A January 1 date is not evidence that a user meant an entire year.
-- Existing populated dates were entered with day precision. Future year-only
-- dates are explicit and normalized to January 1 for range comparisons.
ALTER TABLE documents ADD COLUMN document_date_precision text;
UPDATE documents SET document_date_precision='day' WHERE document_date IS NOT NULL;
ALTER TABLE documents ADD CONSTRAINT documents_date_precision_check CHECK (
    (document_date IS NULL AND document_date_precision IS NULL)
    OR (document_date IS NOT NULL AND document_date_precision IN ('day','year')
        AND (document_date_precision <> 'year' OR
             (extract(month FROM document_date)=1 AND extract(day FROM document_date)=1)))
);
