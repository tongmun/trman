-- MsgMan과 같은 데이터베이스에서 운영자가 적용한다. 실행 역할 trman은 별도 준비한다.
BEGIN;
CREATE SCHEMA IF NOT EXISTS trman;
CREATE TABLE IF NOT EXISTS trman.events (
  seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL,
  revision bigint NOT NULL CHECK (revision>0),
  generation bigint NOT NULL CHECK (generation>0),
  action text NOT NULL CHECK (action IN ('install','update','resume','stop','retire')),
  actor text NOT NULL,
  approval text NOT NULL,
  release jsonb NOT NULL,
  state text NOT NULL CHECK (state IN ('pending','running','failed','stopped','retired')),
  stage text NOT NULL,
  reason text NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE(name, revision, stage, state)
);
CREATE INDEX IF NOT EXISTS events_latest ON trman.events(name, seq DESC);
REVOKE ALL ON SCHEMA trman FROM PUBLIC;
REVOKE ALL ON trman.events FROM PUBLIC;
GRANT USAGE ON SCHEMA trman TO trman;
GRANT SELECT, INSERT ON trman.events TO trman;
CREATE TABLE IF NOT EXISTS trman.tasks(
 request_id text PRIMARY KEY,
 name text NOT NULL,
 generation bigint NOT NULL CHECK(generation>0),
 mission text NOT NULL,
 scope_hash text NOT NULL,
 policy_version bigint,
 state text NOT NULL CHECK(state IN ('received','authorized','created','denied','unknown')),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
REVOKE ALL ON trman.tasks FROM PUBLIC;
GRANT SELECT,INSERT,UPDATE(policy_version,state) ON trman.tasks TO trman;
COMMIT;
