ALTER TABLE persons
    ALTER COLUMN gender DROP DEFAULT,
    ALTER COLUMN gender TYPE text USING CASE WHEN gender::text = 'nonbinary' THEN 'other' ELSE gender::text END;

DROP TYPE person_gender;

CREATE TYPE person_gender AS ENUM ('unspecified', 'female', 'male', 'other');

ALTER TABLE persons
    ALTER COLUMN gender TYPE person_gender USING gender::person_gender,
    ALTER COLUMN gender SET DEFAULT 'unspecified';
