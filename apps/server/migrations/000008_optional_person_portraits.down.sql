UPDATE persons
SET portrait_filename = 'portrait.webp', portrait_mime_type = 'image/webp'
WHERE portrait_filename IS NULL OR portrait_mime_type IS NULL;

ALTER TABLE persons
    ALTER COLUMN portrait_filename SET NOT NULL,
    ALTER COLUMN portrait_mime_type SET NOT NULL;

