CREATE TABLE IF NOT EXISTS shifts (
 id BIGSERIAL PRIMARY KEY,name TEXT NOT NULL,start_time TIME NOT NULL,end_time TIME NOT NULL,cross_day BOOLEAN NOT NULL DEFAULT false,
 enabled BOOLEAN NOT NULL DEFAULT true,archived_at TIMESTAMPTZ,version INT NOT NULL DEFAULT 1,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS schedules (
 id BIGSERIAL PRIMARY KEY,florist_id BIGINT NOT NULL REFERENCES florists(id),shift_id BIGINT NOT NULL REFERENCES shifts(id),
 work_date DATE NOT NULL,starts_at TIMESTAMPTZ NOT NULL,ends_at TIMESTAMPTZ NOT NULL,
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN('active','changed','cancelled')),version INT NOT NULL DEFAULT 1,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),CHECK(ends_at>starts_at));
CREATE INDEX IF NOT EXISTS idx_schedules_florist_time ON schedules(florist_id,starts_at,ends_at);
CREATE TABLE IF NOT EXISTS schedule_history (
 id BIGSERIAL PRIMARY KEY,schedule_id BIGINT NOT NULL REFERENCES schedules(id),action TEXT NOT NULL,
 before_snapshot JSONB NOT NULL,after_snapshot JSONB NOT NULL,operator TEXT NOT NULL DEFAULT '',created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS leave_records (
 id BIGSERIAL PRIMARY KEY,florist_id BIGINT NOT NULL REFERENCES florists(id),starts_at TIMESTAMPTZ NOT NULL,ends_at TIMESTAMPTZ NOT NULL,
 reason TEXT NOT NULL,status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN('pending','approved','rejected')),version INT NOT NULL DEFAULT 1,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),CHECK(ends_at>starts_at));
CREATE INDEX IF NOT EXISTS idx_leave_florist_time ON leave_records(florist_id,starts_at,ends_at,status);
CREATE TABLE IF NOT EXISTS leave_history (
 id BIGSERIAL PRIMARY KEY,leave_id BIGINT NOT NULL REFERENCES leave_records(id),from_status TEXT NOT NULL,to_status TEXT NOT NULL,
 operator TEXT NOT NULL DEFAULT '',note TEXT NOT NULL DEFAULT '',created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS task_work_logs (
 id BIGSERIAL PRIMARY KEY,task_id BIGINT NOT NULL UNIQUE REFERENCES production_tasks(id),order_id BIGINT NOT NULL REFERENCES orders(id),
 florist_id BIGINT NOT NULL REFERENCES florists(id),actual_start TIMESTAMPTZ NOT NULL,actual_end TIMESTAMPTZ,duration_minutes INT NOT NULL DEFAULT 0 CHECK(duration_minutes>=0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now());
