CREATE TABLE IF NOT EXISTS reviews (
 id BIGSERIAL PRIMARY KEY,order_id BIGINT NOT NULL UNIQUE REFERENCES orders(id),order_number TEXT NOT NULL,
 customer_id BIGINT NOT NULL REFERENCES customers(id),customer_name TEXT NOT NULL,overall_score INT NOT NULL CHECK(overall_score BETWEEN 1 AND 5),
 content TEXT NOT NULL DEFAULT '',images JSONB NOT NULL DEFAULT '[]',status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN('pending','approved','hidden','rejected')),
 version INT NOT NULL DEFAULT 1,created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS idx_reviews_customer_status ON reviews(customer_id,status);
CREATE TABLE IF NOT EXISTS review_details (
 id BIGSERIAL PRIMARY KEY,review_id BIGINT NOT NULL REFERENCES reviews(id),order_detail_id BIGINT NOT NULL REFERENCES order_details(id),
 product_id BIGINT NOT NULL,product_name TEXT NOT NULL,score INT NOT NULL CHECK(score BETWEEN 1 AND 5),content TEXT NOT NULL DEFAULT '',
 images JSONB NOT NULL DEFAULT '[]',UNIQUE(review_id,order_detail_id));
CREATE INDEX IF NOT EXISTS idx_review_details_product ON review_details(product_id);
CREATE TABLE IF NOT EXISTS review_replies (
 id BIGSERIAL PRIMARY KEY,review_id BIGINT NOT NULL REFERENCES reviews(id),content TEXT NOT NULL,operator TEXT NOT NULL DEFAULT '',created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS review_audits (
 id BIGSERIAL PRIMARY KEY,review_id BIGINT NOT NULL REFERENCES reviews(id),from_status TEXT NOT NULL,to_status TEXT NOT NULL,
 reason TEXT NOT NULL DEFAULT '',operator TEXT NOT NULL DEFAULT '',created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS review_tags (
 id BIGSERIAL PRIMARY KEY,review_id BIGINT NOT NULL REFERENCES reviews(id),review_detail_id BIGINT REFERENCES review_details(id),tag TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),UNIQUE(review_detail_id,tag));
CREATE INDEX IF NOT EXISTS idx_review_tags_tag ON review_tags(tag);
