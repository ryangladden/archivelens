CREATE TYPE person_gender AS ENUM ('unspecified', 'female', 'male', 'nonbinary', 'other');

ALTER TABLE persons
    ADD COLUMN gender person_gender NOT NULL DEFAULT 'unspecified';

CREATE TYPE person_relationship_type AS ENUM (
    'husband', 'wife', 'spouse', 'partner', 'fiance', 'fiancee', 'boyfriend', 'girlfriend', 'ex_husband', 'ex_wife', 'former_spouse', 'ex_partner',
    'mother', 'father', 'parent', 'stepmother', 'stepfather', 'stepparent', 'foster_mother', 'foster_father', 'foster_parent', 'adoptive_mother', 'adoptive_father', 'adoptive_parent',
    'son', 'daughter', 'child', 'stepson', 'stepdaughter', 'stepchild', 'foster_son', 'foster_daughter', 'foster_child', 'adopted_son', 'adopted_daughter', 'adopted_child',
    'brother', 'sister', 'sibling', 'stepbrother', 'stepsister', 'stepsibling', 'half_brother', 'half_sister', 'half_sibling', 'foster_brother', 'foster_sister', 'foster_sibling',
    'grandmother', 'grandfather', 'grandparent', 'grandson', 'granddaughter', 'grandchild', 'great_grandmother', 'great_grandfather', 'great_grandparent', 'great_grandson', 'great_granddaughter', 'great_grandchild',
    'aunt', 'uncle', 'aunt_or_uncle', 'niece', 'nephew', 'niece_or_nephew', 'great_aunt', 'great_uncle', 'great_aunt_or_uncle', 'great_niece', 'great_nephew', 'great_niece_or_nephew',
    'mother_in_law', 'father_in_law', 'parent_in_law', 'son_in_law', 'daughter_in_law', 'child_in_law', 'brother_in_law', 'sister_in_law', 'sibling_in_law',
    'guardian', 'ward', 'friend', 'best_friend', 'family_friend', 'childhood_friend', 'acquaintance', 'roommate', 'neighbor', 'coworker', 'boss', 'employee', 'business_partner', 'client', 'service_provider', 'teacher', 'professor', 'student', 'classmate', 'mentor', 'mentee', 'coach', 'athlete', 'teammate', 'caregiver', 'care_recipient', 'religious_leader', 'congregant', 'landlord', 'tenant'
);

CREATE TABLE person_person_relationships (
    id uuid PRIMARY KEY,
    relationship_group_id uuid NOT NULL,
    from_person_id uuid NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    to_person_id uuid NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    relationship person_relationship_type NOT NULL,
    inverse_relationship person_relationship_type NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (from_person_id <> to_person_id),
    UNIQUE (from_person_id, to_person_id)
);

CREATE INDEX person_person_relationships_from_person_id_idx ON person_person_relationships(from_person_id);
CREATE INDEX person_person_relationships_to_person_id_idx ON person_person_relationships(to_person_id);
CREATE INDEX person_person_relationships_group_id_idx ON person_person_relationships(relationship_group_id);
