ALTER TABLE orders ADD COLUMN IF NOT EXISTS gross_amount BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS discount_amount BIGINT NOT NULL DEFAULT 0;
UPDATE orders SET gross_amount=total_amount WHERE gross_amount=0;

CREATE TABLE IF NOT EXISTS promotions (
 id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL CHECK(type IN('full_reduction','discount','fixed')),
 threshold_amount BIGINT NOT NULL DEFAULT 0 CHECK(threshold_amount>=0), discount_value BIGINT NOT NULL CHECK(discount_value>0),
 starts_at TIMESTAMPTZ NOT NULL, ends_at TIMESTAMPTZ NOT NULL, total_limit INT NOT NULL CHECK(total_limit>0),
 per_user_limit INT NOT NULL CHECK(per_user_limit>0), enabled BOOLEAN NOT NULL DEFAULT true, archived_at TIMESTAMPTZ,
 version INT NOT NULL DEFAULT 1, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK(ends_at>starts_at));
CREATE TABLE IF NOT EXISTS promotion_products (
 promotion_id BIGINT NOT NULL REFERENCES promotions(id), product_id BIGINT NOT NULL REFERENCES products(id),
 PRIMARY KEY(promotion_id,product_id));
CREATE INDEX IF NOT EXISTS idx_promotion_products_product ON promotion_products(product_id);

CREATE TABLE IF NOT EXISTS coupon_templates (
 id BIGSERIAL PRIMARY KEY, promotion_id BIGINT NOT NULL REFERENCES promotions(id), name TEXT NOT NULL,
 starts_at TIMESTAMPTZ NOT NULL, ends_at TIMESTAMPTZ NOT NULL, total_limit INT NOT NULL CHECK(total_limit>0),
 issued INT NOT NULL DEFAULT 0 CHECK(issued>=0), per_user_limit INT NOT NULL CHECK(per_user_limit>0), enabled BOOLEAN NOT NULL DEFAULT true,
 archived_at TIMESTAMPTZ, version INT NOT NULL DEFAULT 1, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK(ends_at>starts_at));
CREATE TABLE IF NOT EXISTS user_coupons (
 id BIGSERIAL PRIMARY KEY, template_id BIGINT NOT NULL REFERENCES coupon_templates(id), customer_id BIGINT NOT NULL REFERENCES customers(id),
 code TEXT NOT NULL UNIQUE, status TEXT NOT NULL DEFAULT 'available' CHECK(status IN('available','locked','used','revoked')),
 order_id BIGINT REFERENCES orders(id), locked_at TIMESTAMPTZ, used_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS idx_user_coupons_customer ON user_coupons(customer_id,status);

CREATE TABLE IF NOT EXISTS order_discounts (
 id BIGSERIAL PRIMARY KEY, order_id BIGINT NOT NULL UNIQUE REFERENCES orders(id), coupon_id BIGINT NOT NULL REFERENCES user_coupons(id),
 promotion_id BIGINT NOT NULL REFERENCES promotions(id), promotion_name TEXT NOT NULL, promotion_type TEXT NOT NULL,
 eligible_amount BIGINT NOT NULL, discount_amount BIGINT NOT NULL, rule_snapshot JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS coupon_usage_records (
 id BIGSERIAL PRIMARY KEY, coupon_id BIGINT NOT NULL REFERENCES user_coupons(id), order_id BIGINT REFERENCES orders(id),
 customer_id BIGINT NOT NULL REFERENCES customers(id), action TEXT NOT NULL CHECK(action IN('issue','claim','lock','use','release','revoke')),
 discount_amount BIGINT NOT NULL DEFAULT 0, created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS idx_coupon_usage_coupon ON coupon_usage_records(coupon_id,created_at);
