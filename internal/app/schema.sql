
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE TABLE IF NOT EXISTS users(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text NOT NULL, email text UNIQUE NOT NULL);
CREATE TABLE IF NOT EXISTS organizations(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text NOT NULL, slug text UNIQUE NOT NULL, accent text NOT NULL DEFAULT '#24644d', timezone text NOT NULL DEFAULT 'America/New_York', approval_required boolean NOT NULL DEFAULT false, max_duration_hours int NOT NULL DEFAULT 168 CHECK(max_duration_hours>0));
CREATE TABLE IF NOT EXISTS memberships(org_id uuid REFERENCES organizations(id),user_id uuid REFERENCES users(id),role text NOT NULL CHECK(role IN ('owner','manager','borrower')),PRIMARY KEY(org_id,user_id));
CREATE TABLE IF NOT EXISTS assets(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),org_id uuid NOT NULL REFERENCES organizations(id),name text NOT NULL,category text NOT NULL,description text NOT NULL DEFAULT '',tag text NOT NULL,location text NOT NULL,icon text NOT NULL DEFAULT 'camera',enabled boolean NOT NULL DEFAULT true,UNIQUE(org_id,id),UNIQUE(org_id,tag));
CREATE TABLE IF NOT EXISTS reservations(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),org_id uuid NOT NULL REFERENCES organizations(id),asset_id uuid NOT NULL,user_id uuid NOT NULL REFERENCES users(id),starts_at timestamptz NOT NULL,ends_at timestamptz NOT NULL,status text NOT NULL CHECK(status IN ('pending','confirmed','checked_out','returned','cancelled','waitlisted','offered','expired')),offer_expires_at timestamptz,created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),CHECK(ends_at>starts_at),FOREIGN KEY(org_id,asset_id) REFERENCES assets(org_id,id),UNIQUE(org_id,id),EXCLUDE USING gist(org_id WITH =,asset_id WITH =,tstzrange(starts_at,ends_at,'[)') WITH &&) WHERE(status IN ('pending','confirmed','checked_out','offered')));
CREATE TABLE IF NOT EXISTS idempotency(org_id uuid NOT NULL REFERENCES organizations(id),user_id uuid NOT NULL REFERENCES users(id),key text NOT NULL,fingerprint text NOT NULL,reservation_id uuid NOT NULL,PRIMARY KEY(org_id,user_id,key),FOREIGN KEY(org_id,reservation_id) REFERENCES reservations(org_id,id));
CREATE TABLE IF NOT EXISTS events(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id uuid NOT NULL REFERENCES organizations(id),reservation_id uuid NOT NULL,actor_id uuid REFERENCES users(id),action text NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),FOREIGN KEY(org_id,reservation_id) REFERENCES reservations(org_id,id));
CREATE TABLE IF NOT EXISTS outbox(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id uuid NOT NULL REFERENCES organizations(id),reservation_id uuid NOT NULL,event_id bigint NOT NULL UNIQUE REFERENCES events(id),delivered_at timestamptz,FOREIGN KEY(org_id,reservation_id) REFERENCES reservations(org_id,id));
CREATE TABLE IF NOT EXISTS notifications(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id uuid NOT NULL REFERENCES organizations(id),user_id uuid NOT NULL REFERENCES users(id),event_id bigint NOT NULL UNIQUE REFERENCES events(id),message text NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS reservations_queue ON reservations(org_id,status,created_at);
DO $$ BEGIN IF NOT EXISTS(SELECT FROM pg_roles WHERE rolname='commongear_tenant') THEN CREATE ROLE commongear_tenant NOLOGIN; END IF; END $$;
GRANT USAGE ON SCHEMA public TO commongear_tenant;
GRANT SELECT ON users,organizations,memberships TO commongear_tenant;
GRANT SELECT,INSERT,UPDATE ON assets,reservations,idempotency,events,outbox,notifications TO commongear_tenant;
GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO commongear_tenant;
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['assets','reservations','idempotency','events','outbox','notifications'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
 EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
 IF NOT EXISTS(SELECT FROM pg_policies WHERE tablename=t AND policyname='tenant_isolation') THEN
 EXECUTE format('CREATE POLICY tenant_isolation ON %I USING(org_id::text = current_setting(''app.org_id'',true)) WITH CHECK(org_id::text = current_setting(''app.org_id'',true))',t);
 END IF; END LOOP; END $$;
