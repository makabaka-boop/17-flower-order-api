-- 002_aftersales.sql: after-sales processing module (迭代二).
-- Adds aftersale tickets, aftersale details, processing records and refund
-- records, plus the supporting stats. Monetary values stay in cents (int64)
-- to match the rest of the schema.
CREATE SEQUENCE IF NOT EXISTS aftersale_number_seq START 1;

CREATE TABLE IF NOT EXISTS aftersales (id BIGSERIAL PRIMARY KEY,number TEXT NOT NULL UNIQUE,order_id BIGINT NOT NULL REFERENCES orders(id),customer_id BIGINT NOT NULL REFERENCES customers(id),status TEXT NOT NULL DEFAULT 'pending_review' CHECK(status IN('pending_review','processing','completed','rejected')),reason TEXT NOT NULL CHECK(reason IN('short','damaged','delay','other')),description TEXT NOT NULL DEFAULT '',plan TEXT NOT NULL DEFAULT '' CHECK(plan IN('','remake','partial_refund','record_only')),refund_amount BIGINT NOT NULL DEFAULT 0 CHECK(refund_amount>=0),operator TEXT NOT NULL DEFAULT '',handled_at TIMESTAMPTZ,completed_at TIMESTAMPTZ,version INT NOT NULL DEFAULT 1,created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS idx_aftersales_order ON aftersales(order_id); CREATE INDEX IF NOT EXISTS idx_aftersales_status ON aftersales(status); CREATE INDEX IF NOT EXISTS idx_aftersales_customer ON aftersales(customer_id);
-- At most one in-progress (non-terminal) aftersale per order.
CREATE UNIQUE INDEX IF NOT EXISTS idx_aftersales_order_active ON aftersales(order_id) WHERE status IN('pending_review','processing');

CREATE TABLE IF NOT EXISTS aftersale_details (id BIGSERIAL PRIMARY KEY,aftersale_id BIGINT NOT NULL REFERENCES aftersales(id) ON DELETE CASCADE,order_detail_id BIGINT NOT NULL REFERENCES order_details(id),product_id BIGINT NOT NULL REFERENCES products(id),product_name TEXT NOT NULL,flower_name TEXT NOT NULL DEFAULT '',unit_price BIGINT NOT NULL DEFAULT 0,quantity INT NOT NULL CHECK(quantity>0),created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS idx_aftersale_details_aftersale ON aftersale_details(aftersale_id); CREATE INDEX IF NOT EXISTS idx_aftersale_details_product ON aftersale_details(product_id);

CREATE TABLE IF NOT EXISTS aftersale_records (id BIGSERIAL PRIMARY KEY,aftersale_id BIGINT NOT NULL REFERENCES aftersales(id) ON DELETE CASCADE,action TEXT NOT NULL CHECK(action IN('apply','accept','reject','complete','refund','remake')),from_status TEXT NOT NULL DEFAULT '',to_status TEXT NOT NULL DEFAULT '',amount BIGINT NOT NULL DEFAULT 0,plan TEXT NOT NULL DEFAULT '',reason TEXT NOT NULL DEFAULT '',note TEXT NOT NULL DEFAULT '',operator TEXT NOT NULL DEFAULT '',created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS idx_aftersale_records_aftersale ON aftersale_records(aftersale_id);
-- A plan=remake aftersale may create its remake tasks/record at most once. The
-- partial unique index backs this up at the DB level so that two concurrent
-- remake requests on the same aftersale cannot both insert a remake record (and
-- thus cannot both create a duplicate set of production tasks).
CREATE UNIQUE INDEX IF NOT EXISTS idx_aftersale_records_remake ON aftersale_records(aftersale_id) WHERE action='remake';

CREATE TABLE IF NOT EXISTS aftersale_refunds (id BIGSERIAL PRIMARY KEY,aftersale_id BIGINT NOT NULL REFERENCES aftersales(id) ON DELETE CASCADE,order_id BIGINT NOT NULL REFERENCES orders(id),amount BIGINT NOT NULL CHECK(amount>0),reason TEXT NOT NULL DEFAULT '',operator TEXT NOT NULL DEFAULT '',created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS idx_aftersale_refunds_aftersale ON aftersale_refunds(aftersale_id); CREATE INDEX IF NOT EXISTS idx_aftersale_refunds_order ON aftersale_refunds(order_id);
