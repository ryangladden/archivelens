ALTER TABLE persons DROP CONSTRAINT persons_portrait_mime_type_check;
ALTER TABLE persons ADD CONSTRAINT persons_portrait_mime_type_check
    CHECK (portrait_mime_type IN ('image/jpeg', 'image/png', 'image/webp'));
