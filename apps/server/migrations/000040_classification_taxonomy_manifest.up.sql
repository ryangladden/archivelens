ALTER TABLE classification_runs
    ADD COLUMN taxonomy_manifest jsonb NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(taxonomy_manifest) = 'object' AND octet_length(taxonomy_manifest::text) <= 65536);

-- Preserve historical catalog keys without claiming their definitions are current.
-- `complete` records only keys with per-segment score coverage in persisted data;
-- secondary-emotion candidate scores were never stored, so legacy runs cannot prove
-- a negative for those labels. Compatibility is by label key, not hash equality.
UPDATE classification_runs AS run
SET taxonomy_manifest = jsonb_build_object(
    'version', 0,
    'hash', 'legacy:' || run.emotion_taxonomy_version || ':' || run.theme_taxonomy_version,
    'emotions', (
        SELECT jsonb_object_agg(label, to_jsonb('legacy'::text))
        FROM unnest(CASE run.emotion_taxonomy_version WHEN 'emotions-v2' THEN ARRAY[
            'joy','sadness','anger','fear','disgust','surprise',
            'excited','hopeful','happy','content','calm','relieved','affectionate','grateful','proud',
            'sad','disappointed','lonely','grieving','nostalgic','angry','frustrated','disgusted',
            'anxious','fearful','anxious_anticipation','surprised','curious','awe','amused','regretful',
            'guilty','ashamed','embarrassed','discouraged','compassionate','sarcastic','neutral'
        ]::text[] ELSE ARRAY[]::text[] END) AS labels(label)
    ),
    'themes', (
        SELECT jsonb_object_agg(label, to_jsonb('legacy'::text))
        FROM unnest(CASE run.theme_taxonomy_version
          WHEN 'themes-v2' THEN ARRAY[
            'family_life','parenthood','childhood','sibling_relationships','extended_family','adoption_foster_care','family_traditions','ancestry_heritage','family_conflict','caregiving',
            'partnership_marriage','friendship','romantic_relationships','courtship_dating','sexuality_and_intimacy','separation_divorce','bereavement','community_belonging','social_isolation','trust_betrayal',
            'apology_forgiveness','mentorship','identity_self_discovery','coming_of_age','cultural_identity','faith_religion','body_image_embodiment','moral_choices','gender_roles','independence_autonomy',
            'education_learning','career_work','ambition_achievement','unemployment','economic_hardship','housing_insecurity','illness_health','mental_health_wellbeing','disability_accessibility','recovery_healing',
            'addiction_substance_use','pregnancy_childbirth','fertility_and_pregnancy_loss','end_of_life_mortality','aging_retirement','major_life_transition','adversity_survival','violence_safety_and_escape','resilience','sacrifice_duty',
            'home_domestic_life','hometown','moving_relocation','migration_displacement','travel_journey','nature_landscape','rural_urban_life','personal_memory','nostalgia','life_review_legacy',
            'milestones','historical_change','generational_change','daily_routine','food_cooking','celebrations_rituals','hobbies_leisure','creative_expression','animals_pets','money_possessions',
            'social_class_mobility','discrimination_injustice','incarceration_reentry','political_civic_life','activism_social_change','service_volunteering','war_military_service','law_justice','technology_social_change',
            'overcoming_obstacles','personal_growth','self_understanding','self_acceptance','inspiration_role_models','coping_strategies','mutual_support','empathy_perspective_taking','connection_across_differences',
            'reconnection_reconciliation','meaning_after_adversity','agency_empowerment','learning_from_experience','letters_distance_communication','secrets_confession','promises_commitment','truth_testimony'
          ]::text[]
          WHEN 'themes-v3' THEN ARRAY[
            'family_life','parenthood','childhood','sibling_relationships','extended_family','adoption_foster_care','family_traditions','ancestry_heritage','family_conflict','caregiving',
            'partnership_marriage','friendship','romantic_relationships','courtship_dating','sexuality_and_intimacy','separation_divorce','bereavement','community_belonging','social_isolation','trust_betrayal',
            'apology_forgiveness','mentorship','requests_and_favors','disagreement_and_repair','shared_experiences','identity_self_discovery','coming_of_age','cultural_identity','faith_religion','body_image_embodiment',
            'moral_choices','gender_roles','independence_autonomy','beliefs_put_into_practice','finding_ones_place','education_learning','career_work','ambition_achievement','unemployment','economic_hardship',
            'housing_insecurity','illness_health','mental_health_wellbeing','disability_accessibility','recovery_healing','addiction_substance_use','pregnancy_childbirth','fertility_and_pregnancy_loss','end_of_life_mortality','aging_retirement',
            'major_life_transition','adversity_survival','violence_safety_and_escape','resilience','sacrifice_duty','decisions_and_tradeoffs','plans_and_possibilities','expectations_and_pressure','setbacks_and_disappointments',
            'opportunity_and_limitation','responsibility','home_domestic_life','hometown','moving_relocation','migration_displacement','travel_journey','nature_landscape','rural_urban_life','visits_and_reunions',
            'departures_and_returns','living_at_a_distance','personal_memory','nostalgia','life_review_legacy','milestones','historical_change','generational_change','waiting_and_anticipation','continuity_and_change',
            'daily_routine','food_cooking','celebrations_rituals','hobbies_leisure','creative_expression','animals_pets','money_possessions','social_class_mobility','discrimination_injustice','incarceration_reentry',
            'political_civic_life','activism_social_change','service_volunteering','war_military_service','law_justice','technology_social_change','overcoming_obstacles','personal_growth','self_understanding','self_acceptance',
            'inspiration_role_models','coping_strategies','mutual_support','empathy_perspective_taking','connection_across_differences','reconnection_reconciliation','meaning_after_adversity','agency_empowerment','learning_from_experience',
            'advice_and_guidance','letters_distance_communication','secrets_confession','promises_commitment','truth_testimony','news_and_updates'
          ]::text[]
          ELSE ARRAY[]::text[]
        END) AS labels(label)
    ),
    'complete', jsonb_build_object(
        'emotions', COALESCE((
            SELECT jsonb_object_agg(coverage.label, to_jsonb('legacy'::text))
            FROM (
                SELECT keys.label
                FROM segment_classifications AS classified
                CROSS JOIN LATERAL jsonb_object_keys(classified.base_scores) AS keys(label)
                WHERE classified.classification_run_id = run.id
                GROUP BY keys.label
                HAVING count(DISTINCT classified.segment_id) = run.expected_segment_count
            ) AS coverage
        ), '{}'::jsonb),
        'themes', COALESCE((
            SELECT jsonb_object_agg(coverage.label, to_jsonb('legacy'::text))
            FROM (
                SELECT keys.label
                FROM segment_classifications AS classified
                CROSS JOIN LATERAL jsonb_object_keys(classified.theme_scores) AS keys(label)
                WHERE classified.classification_run_id = run.id
                GROUP BY keys.label
                HAVING count(DISTINCT classified.segment_id) = run.expected_segment_count
            ) AS coverage
        ), '{}'::jsonb)
    )
)
WHERE run.taxonomy_manifest = '{}'::jsonb;
