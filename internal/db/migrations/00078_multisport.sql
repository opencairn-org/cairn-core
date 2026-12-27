-- Multisport events: one activity per leg (swim, transition, ride, …), linked
-- by a per-user group key with the leg's position. The link is derived from
-- the sources on every merge. 'transition' joins the activity types; it only
-- occurs as a leg and is left out of lists, totals and the quota.

-- +goose Up
ALTER TABLE activities
    ADD COLUMN multisport_group     text,
    ADD COLUMN multisport_leg_index integer,
    ADD COLUMN multisport_leg_count integer;

CREATE INDEX activities_multisport_group_idx
    ON activities (user_id, multisport_group, multisport_leg_index)
    WHERE multisport_group IS NOT NULL;

ALTER TABLE activities DROP CONSTRAINT activities_type_check;
ALTER TABLE activities ADD CONSTRAINT activities_type_check
    CHECK (type IN ('ride','run','swim','hike','walk','row','ski','workout',
                    'snowboard','skate','kayak','sup','surf','golf','climb','tennis','elliptical','wheelchair',
                    'transition'));

ALTER TABLE activity_classification_overrides DROP CONSTRAINT activity_classification_overrides_type_check;
ALTER TABLE activity_classification_overrides ADD CONSTRAINT activity_classification_overrides_type_check
    CHECK (type IS NULL OR type IN ('ride','run','swim','hike','walk','row','ski','workout',
                    'snowboard','skate','kayak','sup','surf','golf','climb','tennis','elliptical','wheelchair',
                    'transition'));

-- +goose Down
-- Rows of type 'transition' would violate the narrowed CHECK; they are legs
-- without meaning once the link is gone, so they are soft-deleted and retyped.
UPDATE activities SET type = 'workout', deleted_at = COALESCE(deleted_at, now()) WHERE type = 'transition';
UPDATE activity_classification_overrides SET type = NULL WHERE type = 'transition';

ALTER TABLE activity_classification_overrides DROP CONSTRAINT activity_classification_overrides_type_check;
ALTER TABLE activity_classification_overrides ADD CONSTRAINT activity_classification_overrides_type_check
    CHECK (type IS NULL OR type IN ('ride','run','swim','hike','walk','row','ski','workout',
                    'snowboard','skate','kayak','sup','surf','golf','climb','tennis','elliptical','wheelchair'));

ALTER TABLE activities DROP CONSTRAINT activities_type_check;
ALTER TABLE activities ADD CONSTRAINT activities_type_check
    CHECK (type IN ('ride','run','swim','hike','walk','row','ski','workout',
                    'snowboard','skate','kayak','sup','surf','golf','climb','tennis','elliptical','wheelchair'));

DROP INDEX IF EXISTS activities_multisport_group_idx;
ALTER TABLE activities
    DROP COLUMN IF EXISTS multisport_leg_count,
    DROP COLUMN IF EXISTS multisport_leg_index,
    DROP COLUMN IF EXISTS multisport_group;
