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
-- 승인된 판과 실측한 배포가 일치할 때만 희망 경로를 대여한다.
CREATE TABLE IF NOT EXISTS trman.web_bindings (
 name text PRIMARY KEY, generation bigint NOT NULL CHECK(generation>0),
 token uuid NOT NULL DEFAULT gen_random_uuid(), stage text NOT NULL,
 expires_at timestamptz NOT NULL
);
-- 각 소비자는 자신의 DB 역할로만 관측을 확인한다. 운영 권한은 별도 승인한다.
CREATE TABLE IF NOT EXISTS trman.web_receipts (
 name text NOT NULL, token uuid NOT NULL, observer text NOT NULL DEFAULT current_user,
 confirmed boolean NOT NULL, observed_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 PRIMARY KEY(name, observer), CHECK(observer IN ('gateman','roleman','tongmun','frontman'))
);
-- 관측자와 시각은 접속 역할과 서버 시계에서만 얻는다.
CREATE OR REPLACE FUNCTION trman.stamp_web_receipt() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog AS $$
BEGIN
 IF current_user NOT IN ('trman_web_gateman','trman_web_tongmun','trman_web_frontman','trman_web_roleman') THEN
  RAISE EXCEPTION 'unexpected web observer';
 END IF;
 NEW.observer := substr(current_user,11);
 NEW.observed_at := statement_timestamp();
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION trman.stamp_web_receipt() FROM PUBLIC;
CREATE OR REPLACE TRIGGER stamp_web_receipt BEFORE INSERT OR UPDATE ON trman.web_receipts
 FOR EACH ROW EXECUTE FUNCTION trman.stamp_web_receipt();
ALTER TABLE trman.web_receipts ENABLE ROW LEVEL SECURITY;
DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM pg_policies WHERE schemaname='trman' AND tablename='web_receipts' AND policyname='web_observer') THEN
CREATE POLICY web_observer ON trman.web_receipts USING('trman_web_'||observer=current_user OR current_user='trman')
 WITH CHECK('trman_web_'||observer=current_user);
 END IF; END $$;
CREATE OR REPLACE VIEW trman.web_desired AS
 SELECT b.name,b.generation,b.token,b.expires_at,e.release->>'version' AS version,
        e.release->>'digest' AS digest,e.release->'web' AS web,
        '/'||b.name||'/' AS path,'/api/'||b.name||'/' AS api_path,
        b.name||'.'||b.name||'.svc' AS service,
        EXISTS(SELECT 1 FROM trman.web_receipts r WHERE r.name=b.name AND r.token=b.token
          AND r.confirmed AND r.observer='gateman' AND r.observed_at BETWEEN statement_timestamp()-interval '55 seconds' AND statement_timestamp()) AS gate_ready,
        EXISTS(SELECT 1 FROM trman.web_receipts r WHERE r.name=b.name AND r.token=b.token
          AND r.confirmed AND r.observer='roleman' AND r.observed_at BETWEEN statement_timestamp()-interval '55 seconds' AND statement_timestamp()) AS role_ready,
        EXISTS(SELECT 1 FROM trman.web_receipts r WHERE r.name=b.name AND r.token=b.token
          AND r.confirmed AND r.observer='tongmun' AND r.observed_at BETWEEN statement_timestamp()-interval '55 seconds' AND statement_timestamp()) AS route_ready
 FROM trman.web_bindings b
 CROSS JOIN LATERAL (SELECT generation,state,release FROM trman.events WHERE name=b.name ORDER BY seq DESC LIMIT 1) e
 WHERE e.state='running' AND e.generation=b.generation AND b.stage='ready'
 AND b.expires_at>statement_timestamp();
REVOKE ALL ON trman.web_bindings,trman.web_receipts,trman.web_desired FROM PUBLIC;
GRANT SELECT,INSERT,UPDATE ON trman.web_bindings TO trman;
GRANT SELECT ON trman.web_desired,trman.web_receipts TO trman;
COMMIT;
